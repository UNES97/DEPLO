package deploy

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/secret"
)

// Member is one running service of a Compose application.
type Member struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	Image     string `json:"image"`
	// Config changes whenever the service must be recreated.
	Config string `json:"config"`
	Built  bool   `json:"built"`
}

func (e *Engine) appNetwork(appID int64) string {
	return fmt.Sprintf("deplo-app-%d%s", appID, e.Suffix())
}

// Members returns the services of the live release, or nothing for a single container application.
func (e *Engine) Members(ctx context.Context, appID int64) ([]Member, error) {
	var members []Member
	err := e.DB.QueryRow(ctx, `SELECT COALESCE(d.stack, '[]') FROM apps a JOIN deployments d ON d.id=a.current_deployment_id WHERE a.id=$1`,
		appID).Scan(&members)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return members, err
}

// deployStack releases a Compose application.
//
// Services that are only an image, such as a database, are kept running between releases unless their
// definition changes, so two copies never write to the same data. Built services and the web service
// get new containers, and traffic moves once the web service responds.
func (e *Engine) deployStack(ctx context.Context, j job, logf func(string)) (err error) {
	dir, err := os.MkdirTemp("", "deplo-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if err := e.fetch(ctx, j, src, logf); err != nil {
		return err
	}
	variables, err := e.Env(j.env)
	if err != nil {
		return failure{err: errors.New("could not decrypt environment variables"), hint: "The secret key changed. Save the variables again."}
	}
	stack, missing, err := ReadStack(src, j.composeFile, variables)
	if err != nil {
		return failure{err: err, hint: "Change the Compose file, commit, and deploy again."}
	}
	for _, w := range stack.Warnings {
		logf("Note: " + w)
	}
	if len(missing) > 0 {
		logf("Note: no value for " + strings.Join(missing, ", ") + ". Set them under Environment if the application needs them.")
	}
	if !slices.ContainsFunc(stack.Services, func(s *Service) bool { return s.Name == j.service }) {
		return failure{err: fmt.Errorf("the Compose file has no service named %q", j.service), hint: "Choose the web service in Settings."}
	}

	images := map[string]string{}
	for _, s := range stack.Services {
		if s.Build == nil {
			logf("Pulling image " + s.Image)
			if err := Stream(ctx, nil, logf, "docker", "pull", s.Image); err != nil {
				return failure{err: fmt.Errorf("could not download the image %s", s.Image), hint: "Check the image name and tag."}
			}
			images[s.Name] = s.Image
			continue
		}
		image := fmt.Sprintf("deplo/%s:%d%s-%s", j.slug, j.id, e.Suffix(), strings.ToLower(s.Name))
		logf("Building image " + image)
		args := []string{"build", "--progress=plain", "--label", "deplo.app=" + strconv.FormatInt(j.appID, 10), "-t", image, "-f", s.Build.Dockerfile}
		if s.Build.Target != "" {
			args = append(args, "--target="+s.Build.Target)
		}
		for k, v := range s.Build.Args {
			args = append(args, "--build-arg", k+"="+v)
		}
		if err := Stream(ctx, nil, logf, "docker", append(args, s.Build.Context)...); err != nil {
			return failure{err: fmt.Errorf("the Docker build of %s failed", s.Name), hint: "Find the first ERROR line in the build log."}
		}
		images[s.Name] = image
	}

	previous, err := e.Members(ctx, j.appID)
	if err != nil {
		return err
	}
	network := e.appNetwork(j.appID)
	if _, err := Output(ctx, "docker", "network", "inspect", "--format", "{{.Id}}", network); err != nil {
		if _, err := Output(ctx, "docker", "network", "create", "--label", "deplo.app="+strconv.FormatInt(j.appID, 10), network); err != nil {
			return fmt.Errorf("could not create the application network: %w", err)
		}
	}
	if _, err := e.DB.Exec(ctx, `UPDATE deployments SET status='deploying', port=$2 WHERE id=$1`, j.id, j.port); err != nil {
		return err
	}

	var members []Member
	var created, paused []string
	web := ""
	released := false
	defer func() {
		if released {
			return
		}
		// Put things back: remove what was added and restart what was paused for a replacement.
		look, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		symptoms := e.symptoms(look, j, web)
		// Read every log before removing anything, so that losing a database is not reported as a crash.
		// Healthy services are left out: their start-up messages would mislead the diagnosis.
		for _, c := range created {
			if state, _ := Output(look, "docker", "inspect", "--format", "{{.State.Running}} {{.RestartCount}}", c); c != web && state == "true 0" {
				continue
			}
			logf("--- Last output from " + c + " ---")
			_ = Stream(look, nil, logf, "docker", "logs", "--tail", "30", c)
		}
		for _, c := range created {
			e.remove(c)
		}
		for _, c := range paused {
			if _, err := Output(look, "docker", "start", c); err != nil {
				log.Printf("restarting %s: %v", c, err)
			}
		}
		var f failure
		if errors.As(err, &f) {
			f.symptoms = symptoms
			err = f
		}
	}()

	for _, s := range stack.Services {
		isWeb := s.Name == j.service
		backing := s.Build == nil && !isWeb
		config := s.fingerprint(images[s.Name])
		old := slices.IndexFunc(previous, func(m Member) bool { return m.Name == s.Name })

		if backing && old >= 0 && previous[old].Config == config {
			if state, _ := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}}", previous[old].Container); state == "true" {
				logf("Keeping " + s.Name + " running")
				members = append(members, previous[old])
				continue
			}
		}
		if s.Build == nil && old >= 0 && !isWeb {
			logf("Replacing " + s.Name)
			if _, err := Output(ctx, "docker", "stop", previous[old].Container); err == nil {
				paused = append(paused, previous[old].Container)
			}
		}
		for _, dependency := range s.WaitHealthy {
			i := slices.IndexFunc(members, func(m Member) bool { return m.Name == dependency })
			if i < 0 {
				continue
			}
			logf("Waiting for " + dependency + " to be healthy")
			if err := waitForHealthcheck(ctx, members[i].Container, max(j.healthTimeout, 120)); err != nil {
				return failure{err: fmt.Errorf("%s did not become healthy", dependency), hint: "Read its output below."}
			}
		}

		// The web service is reached by name, so it keeps the short name that fits a DNS label.
		container := fmt.Sprintf("deplo-%s-%d%s", j.slug, j.id, e.Suffix())
		if !isWeb {
			container += "-" + strings.ToLower(s.Name)
		}
		members = append(members, Member{Name: s.Name, Container: container, Image: images[s.Name], Config: config, Built: s.Build != nil})
		// Recorded before it exists, so that a restart of DEPLO can clean it up.
		e.exec(`UPDATE deployments SET stack=$2, container=CASE WHEN $3 THEN $4 ELSE container END WHERE id=$1`, j.id, members, isWeb, container)
		created = append(created, container)
		if isWeb {
			web = container
		}
		logf("Starting " + s.Name)
		if err := e.startService(ctx, j, s, container, network, images[s.Name], variables, isWeb, logf); err != nil {
			return failure{err: fmt.Errorf("could not start %s: %w", s.Name, err), hint: "Check the service definition in the Compose file."}
		}
	}
	e.exec(`UPDATE deployments SET stack=$2, container=$3 WHERE id=$1`, j.id, members, web)

	if err := e.waitHealthy(ctx, j, web, logf); err != nil {
		return err
	}
	for _, m := range members {
		if state, _ := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}} {{.RestartCount}}", m.Container); slices.Contains(created, m.Container) && state != "true 0" {
			return failure{err: fmt.Errorf("the service %s stopped during startup", m.Name), hint: "Read its output below."}
		}
	}
	if err := e.release(ctx, j); err != nil {
		return err
	}
	released = true
	e.finishRelease(j, members, logf)
	return nil
}

// fingerprint covers everything that decides how a service's container is created.
func (s *Service) fingerprint(image string) string {
	copied := map[string]string{}
	for _, f := range s.Files {
		var archive bytes.Buffer
		if err := writeArchive(&archive, f.Source, f.Target); err == nil {
			copied[f.Target] = secret.Hash(archive.String())
		}
	}
	data, _ := json.Marshal([]any{image, s.Command, s.Entry, s.Env, s.Mounts, copied, s.Health, s.User, s.Workdir})
	return secret.Hash(string(data))[:16]
}

func (e *Engine) startService(ctx context.Context, j job, s *Service, container, network, image string,
	variables map[string]string, isWeb bool, logf func(string)) error {
	env := map[string]string{}
	for k, v := range s.Env {
		env[k] = v
	}
	// Variables saved in DEPLO reach the application's own code and win over the file.
	if s.Build != nil || isWeb {
		for k, v := range variables {
			env[k] = v
		}
	}
	if _, ok := env["PORT"]; !ok && isWeb {
		env["PORT"] = strconv.Itoa(j.port)
	}
	if err := ValidateEnv(env); err != nil {
		return err
	}
	file, err := os.CreateTemp("", "deplo-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	for k, v := range env {
		fmt.Fprintf(file, "%s=%s\n", k, v)
	}
	if err := file.Close(); err != nil {
		return err
	}

	label := "deplo.app=" + strconv.FormatInt(j.appID, 10)
	args := []string{"create", "--name", container, "--label", label, "--label", "deplo.managed=true",
		"--restart", "unless-stopped", "--memory", fmt.Sprintf("%dm", j.memoryMB), "--security-opt", "no-new-privileges",
		"--log-opt", "max-size=10m", "--log-opt", "max-file=3", "--env-file", file.Name(),
		"--network", network, "--network-alias", s.Name}
	for _, m := range s.Mounts {
		volume := volumeName(j.slug, "compose:"+m.Volume) + e.Suffix()
		if _, err := Output(ctx, "docker", "volume", "create", "--label", label, volume); err != nil {
			return err
		}
		spec := volume + ":" + m.Target
		if m.ReadOnly {
			spec += ":ro"
		}
		args = append(args, "-v", spec)
	}
	if h := s.Health; h != nil {
		args = append(args, "--health-cmd="+h.Command, "--health-interval="+h.Interval, "--health-retries="+strconv.Itoa(h.Retries))
	}
	if s.User != "" {
		args = append(args, "--user="+s.User)
	}
	if s.Workdir != "" {
		args = append(args, "--workdir="+s.Workdir)
	}
	command := s.Command
	if len(s.Entry) > 0 {
		args = append(args, "--entrypoint="+s.Entry[0])
		command = append(slices.Clone(s.Entry[1:]), command...)
	}
	if isWeb && e.Network == "" {
		args = append(args, "-p", fmt.Sprintf("127.0.0.1::%d", j.port))
	}
	if _, err := Output(ctx, "docker", append(append(args, image), command...)...); err != nil {
		return err
	}
	for _, f := range s.Files {
		if err := copyInto(ctx, container, f); err != nil {
			return fmt.Errorf("copying %s: %w", path.Base(f.Target), err)
		}
	}
	// Only the web service can be reached from outside the application.
	if isWeb && e.Network != "" {
		if _, err := Output(ctx, "docker", "network", "connect", e.Network, container); err != nil {
			return err
		}
	}
	_, err = Output(ctx, "docker", "start", container)
	return err
}

// writeArchive packs a file or folder as the absolute path target. Links are skipped.
func writeArchive(w io.Writer, source, target string) error {
	archive := tar.NewWriter(w)
	total := int64(0)
	err := filepath.WalkDir(source, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.Name() == ".git" && d.IsDir() {
			return fs.SkipDir
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		header := &tar.Header{Name: strings.TrimPrefix(path.Join(target, filepath.ToSlash(rel)), "/"), Mode: 0o644, ModTime: time.Unix(0, 0)}
		if info.IsDir() {
			header.Typeflag, header.Mode, header.Name = tar.TypeDir, 0o755, header.Name+"/"
			return archive.WriteHeader(header)
		}
		if info.Mode()&0o111 != 0 || strings.HasSuffix(name, ".sh") {
			header.Mode = 0o755
		}
		if total += info.Size(); total > 64<<20 {
			return errors.New("the mounted files are larger than 64 MB")
		}
		header.Size = info.Size()
		if err := archive.WriteHeader(header); err != nil {
			return err
		}
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(archive, f)
		return err
	})
	if err != nil {
		return err
	}
	return archive.Close()
}

func copyInto(ctx context.Context, container string, f CopyFile) error {
	var archive bytes.Buffer
	if err := writeArchive(&archive, f.Source, f.Target); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "docker", "cp", "-", container+":/")
	cmd.Stdin = &archive
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func waitForHealthcheck(ctx context.Context, container string, seconds int) error {
	for deadline := time.Now().Add(time.Duration(seconds) * time.Second); time.Now().Before(deadline); {
		state, err := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}} {{if .State.Health}}{{.State.Health.Status}}{{end}}", container)
		if err != nil {
			return err
		}
		if state == "true healthy" || state == "true" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return errors.New("not healthy in time")
}

// pruneStackImages removes images built for earlier releases of a Compose application.
func (e *Engine) pruneStackImages(ctx context.Context, appID int64) {
	rows, err := e.DB.Query(ctx, `SELECT DISTINCT m->>'image' FROM deployments d, jsonb_array_elements(d.stack) m
		WHERE d.app_id=$1 AND (m->>'built')::boolean AND NOT d.image_removed
		AND d.id IS DISTINCT FROM (SELECT current_deployment_id FROM apps WHERE id=$1)
		AND d.status NOT IN ('queued','building','deploying')
		AND m->>'image' NOT IN (SELECT x->>'image' FROM apps a JOIN deployments c ON c.id=a.current_deployment_id,
			jsonb_array_elements(c.stack) x WHERE a.id=$1)`, appID)
	if err != nil {
		log.Printf("listing old images: %v", err)
		return
	}
	images, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		log.Printf("listing old images: %v", err)
		return
	}
	for _, image := range images {
		_, _ = Output(ctx, "docker", "rmi", image)
	}
}
