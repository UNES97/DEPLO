// Package deploy builds and releases applications with git and the Docker CLI.
package deploy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/UNES97/DEPLO/internal/secret"
)

type Engine struct {
	DB  *pgxpool.Pool
	Box *secret.Box
	// Network, when set, is the Docker network DEPLO shares with applications.
	// When empty, applications are published on a random loopback port.
	Network string
	// BackupDir is where database backups are written.
	BackupDir string
	// Instance is a short id unique to this installation. It keeps the names of containers,
	// images and volumes apart when several installations share one Docker host.
	Instance string

	wake    chan struct{}
	mu      sync.Mutex
	running map[int64]context.CancelFunc
}

type job struct {
	id, appID                                            int64
	trigger, image, slug, repo, branch, dockerfile, name string
	health, env, appImage, composeFile, service          string
	port, memoryMB, healthTimeout                        int
	volumes                                              []string
}

// keepImages is how many successful versions of each application can be rolled back to, including the live one.
const keepImages = 5

// failure carries a suggestion alongside the error shown to the user.
type failure struct {
	err  error
	hint string
	// symptoms is filled in when a container was started, for the diagnosis.
	symptoms Symptoms
}

func (f failure) Error() string { return f.err.Error() }

func NewEngine(db *pgxpool.Pool, box *secret.Box, network string) *Engine {
	return &Engine{DB: db, Box: box, Network: network, wake: make(chan struct{}, 1), running: map[int64]context.CancelFunc{}}
}

func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Recover fails deployments that were interrupted by a restart, removes what they added and
// restarts anything they had paused.
func (e *Engine) Recover(ctx context.Context) error {
	rows, err := e.DB.Query(ctx, `UPDATE deployments SET status='failed', finished_at=now(),
		error='DEPLO restarted while this deployment was running', hint='Deploy again.'
		WHERE status IN ('building','deploying') RETURNING app_id, container, COALESCE(stack, '[]')`)
	if err != nil {
		return err
	}
	type interrupted struct {
		AppID     int64
		Container string
		Stack     []Member
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[interrupted])
	if err != nil {
		return err
	}
	for _, d := range list {
		live, err := e.Members(ctx, d.AppID)
		if err != nil {
			return err
		}
		kept := func(container string) bool {
			return slices.ContainsFunc(live, func(m Member) bool { return m.Container == container })
		}
		if d.Container != "" && !kept(d.Container) {
			e.remove(d.Container)
		}
		for _, m := range d.Stack {
			if m.Container != d.Container && !kept(m.Container) {
				e.remove(m.Container)
			}
		}
		if len(d.Stack) > 0 {
			for _, m := range live {
				_, _ = Output(ctx, "docker", "start", m.Container)
			}
		}
	}
	return nil
}

// Run processes queued deployments one at a time until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		for e.next(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
		case <-ticker.C:
		}
	}
}

func (e *Engine) next(parent context.Context) bool {
	var j job
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()

	// The lock makes claiming and Cancel mutually exclusive.
	e.mu.Lock()
	err := e.DB.QueryRow(ctx, `WITH claimed AS (
			UPDATE deployments SET status='building', started_at=now()
			WHERE id = (SELECT id FROM deployments WHERE status='queued' ORDER BY id LIMIT 1)
			RETURNING id, app_id, trigger, image, port)
		SELECT c.id, c.app_id, c.trigger, c.image, a.slug, a.repo_url, a.branch, a.dockerfile, a.name, a.health_path, a.env,
			CASE WHEN c.port > 0 THEN c.port ELSE a.port END, a.memory_mb, a.health_timeout, a.image, a.volumes,
			a.compose_file, a.compose_service
		FROM claimed c JOIN apps a ON a.id=c.app_id`).Scan(
		&j.id, &j.appID, &j.trigger, &j.image, &j.slug, &j.repo, &j.branch, &j.dockerfile, &j.name, &j.health, &j.env, &j.port,
		&j.memoryMB, &j.healthTimeout, &j.appImage, &j.volumes, &j.composeFile, &j.service)
	if err == nil {
		e.running[j.id] = cancel
	}
	e.mu.Unlock()
	if err != nil {
		return false
	}
	defer func() {
		e.mu.Lock()
		delete(e.running, j.id)
		e.mu.Unlock()
	}()

	if err := e.deploy(ctx, j); err != nil {
		status, message, hint := "failed", err.Error(), ""
		var f failure
		if errors.As(err, &f) {
			hint = f.hint
		}
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			status, message, hint = "cancelled", "Cancelled by user", ""
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			message, hint = "Deployment exceeded 30 minutes", "Check the build log for a step that hangs."
		}
		message = strings.ToUpper(message[:1]) + message[1:]
		e.line(j.id, message)
		e.exec(`UPDATE deployments SET status=$2, error=$3, hint=$4, finished_at=now() WHERE id=$1`, j.id, status, message, hint)
		if status == "failed" {
			e.diagnose(j, f.symptoms)
		}
		e.Activity(j.appID, j.name, fmt.Sprintf("Deployment #%d %s", j.id, status))
		if status == "failed" {
			e.notifyDeployment(j, false, message)
		}
	}
	e.pruneImages(context.Background(), j.appID)
	e.pruneStackImages(context.Background(), j.appID)
	return true
}

// diagnose looks for a known cause in the log and records it with the deployment.
func (e *Engine) diagnose(j job, s Symptoms) {
	rows, err := e.DB.Query(context.Background(), `SELECT line FROM logs WHERE deployment_id=$1 ORDER BY id DESC LIMIT 200`, j.id)
	if err != nil {
		log.Printf("reading logs: %v", err)
		return
	}
	if s.Log, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		log.Printf("reading logs: %v", err)
		return
	}
	if s.Port == 0 {
		s.Port, s.MemoryMB = j.port, j.memoryMB
	}
	// Without a started container there is nothing to say about ports.
	var started bool
	_ = e.DB.QueryRow(context.Background(), `SELECT container<>'' FROM deployments WHERE id=$1`, j.id).Scan(&started)
	if !started {
		s.Port = 0
	}
	if d := Diagnose(s); d != nil {
		e.exec(`UPDATE deployments SET diagnosis=$2 WHERE id=$1`, j.id, d)
	}
}

// pruneImages removes images of failed deployments and of versions too old to roll back to.
func (e *Engine) pruneImages(ctx context.Context, appID int64) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	rows, err := e.DB.Query(ctx, `SELECT DISTINCT image FROM deployments
		WHERE app_id=$1 AND image<>'' AND NOT image_removed AND image NOT IN (
			SELECT image FROM deployments WHERE app_id=$1 AND status='healthy' AND image<>''
			GROUP BY image ORDER BY max(id) DESC LIMIT $2)
		AND image NOT IN (
			SELECT image FROM deployments WHERE app_id=$1 AND status IN ('queued','building','deploying'))`, appID, keepImages)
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
		if _, err := Output(ctx, "docker", "rmi", image); err != nil && !strings.Contains(err.Error(), "No such image") {
			log.Printf("removing image %s: %v", image, err)
			continue
		}
		e.exec(`UPDATE deployments SET image_removed=true WHERE app_id=$1 AND image=$2`, appID, image)
	}
}

// Suffix ends the names of everything this installation creates.
func (e *Engine) Suffix() string {
	if e.Instance == "" {
		return ""
	}
	return "-" + e.Instance
}

// recorded runs a query for names belonging to an application and keeps those that still exist in Docker.
// Cleanup only ever removes what this installation wrote down.
func (e *Engine) recorded(ctx context.Context, appID int64, query string, existing ...string) ([]string, error) {
	rows, err := e.DB.Query(ctx, query, appID)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out, err := Output(ctx, "docker", existing...)
	if err != nil {
		return nil, err
	}
	present := strings.Fields(out)
	return slices.DeleteFunc(names, func(n string) bool { return !slices.Contains(present, n) }), nil
}

// containers lists every existing container this installation created for an application.
func (e *Engine) containers(ctx context.Context, appID int64) ([]string, error) {
	return e.recorded(ctx, appID, `SELECT container FROM deployments WHERE app_id=$1
		UNION SELECT m->>'container' FROM deployments, jsonb_array_elements(stack) m WHERE app_id=$1`,
		"ps", "-a", "--format", "{{.Names}}")
}

// Cancel stops a queued or running deployment. It reports false if it already finished.
func (e *Engine) Cancel(ctx context.Context, id int64) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if cancel, ok := e.running[id]; ok {
		cancel()
		return true, nil
	}
	tag, err := e.DB.Exec(ctx, `UPDATE deployments SET status='cancelled', finished_at=now() WHERE id=$1 AND status='queued'`, id)
	return tag.RowsAffected() > 0, err
}

func (e *Engine) deploy(ctx context.Context, j job) error {
	logf := func(line string) { e.line(j.id, line) }
	if j.composeFile != "" && j.trigger != "rollback" {
		return e.deployStack(ctx, j, logf)
	}

	if j.trigger == "rollback" {
		logf("Reusing image " + j.image)
		if _, err := Output(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", j.image); err != nil {
			return failure{err: errors.New("the image for that version no longer exists"), hint: "Deploy the commit again instead."}
		}
	} else {
		image, err := e.build(ctx, j, logf)
		if err != nil {
			return err
		}
		j.image = image
	}

	container := fmt.Sprintf("deplo-%s-%d%s", j.slug, j.id, e.Suffix())
	if _, err := e.DB.Exec(ctx, `UPDATE deployments SET status='deploying', image=$2, container=$3, port=$4 WHERE id=$1`,
		j.id, j.image, container, j.port); err != nil {
		return err
	}
	if err := e.start(ctx, j, container, logf); err != nil {
		// Look at the container before removing it.
		look, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		symptoms := e.symptoms(look, j, container)
		logf("--- Last output from the new container ---")
		_ = Stream(look, nil, logf, "docker", "logs", "--tail", "50", container)
		e.remove(container)
		var f failure
		if errors.As(err, &f) {
			f.symptoms = symptoms
			return f
		}
		return err
	}
	if err := e.release(ctx, j); err != nil {
		e.remove(container)
		return err
	}
	e.finishRelease(j, []Member{{Container: container}}, logf)
	return nil
}

// symptoms observes a container whose release failed, for the diagnosis.
func (e *Engine) symptoms(ctx context.Context, j job, container string) Symptoms {
	s := Symptoms{Port: j.port, MemoryMB: j.memoryMB, Timeout: j.healthTimeout}
	if container == "" {
		return s
	}
	if table, err := Output(ctx, "docker", "exec", container, "cat", "/proc/net/tcp", "/proc/net/tcp6"); err == nil {
		s.Listening = parseListeners(table)
	}
	oom, _ := Output(ctx, "docker", "inspect", "--format", "{{.State.OOMKilled}}", container)
	s.OOM = oom == "true"
	state, _ := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}} {{.RestartCount}}", container)
	s.Running = state == "true 0"
	return s
}

// release switches traffic to a deployment.
func (e *Engine) release(ctx context.Context, j job) error {
	tx, err := e.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `UPDATE deployments SET status='healthy', finished_at=now() WHERE id=$1`, j.id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE apps SET current_deployment_id=$1, stopped=false WHERE id=$2`, j.id, j.appID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("the application was deleted during the deployment")
	}
	return tx.Commit(ctx)
}

// finishRelease removes the containers of earlier releases, after traffic has moved.
func (e *Engine) finishRelease(j job, keep []Member, logf func(string)) {
	logf("Deployment is live")
	old, err := e.containers(context.Background(), j.appID)
	if err != nil {
		log.Printf("listing old containers: %v", err)
	}
	for _, name := range old {
		if !slices.ContainsFunc(keep, func(m Member) bool { return m.Container == name }) {
			e.remove(name)
		}
	}
	e.Activity(j.appID, j.name, fmt.Sprintf("Deployment #%d is live", j.id))
	e.notifyDeployment(j, true, "")
}

// Control restarts, stops or starts the live containers of an application.
func (e *Engine) Control(ctx context.Context, appID int64, action string) error {
	var container, name string
	err := e.DB.QueryRow(ctx, `SELECT d.container, a.name FROM apps a JOIN deployments d ON d.id=a.current_deployment_id WHERE a.id=$1`, appID).
		Scan(&container, &name)
	if err != nil {
		return errors.New("this application has no live version yet")
	}
	var past string
	switch action {
	case "restart":
		past = "restarted"
	case "stop":
		past = "stopped"
	case "start":
		past = "started"
	default:
		return errors.New("unknown action")
	}
	containers := []string{container}
	members, err := e.Members(ctx, appID)
	if err != nil {
		return err
	}
	if len(members) > 0 {
		containers = nil
		for _, m := range members {
			containers = append(containers, m.Container)
		}
	}
	if _, err := Output(ctx, "docker", append([]string{action}, containers...)...); err != nil {
		return fmt.Errorf("docker could not %s the application: %w", action, err)
	}
	e.exec(`UPDATE apps SET stopped=$2 WHERE id=$1`, appID, action == "stop")
	e.Activity(appID, name, "Application "+past)
	return nil
}

func (e *Engine) pull(ctx context.Context, j job, logf func(string)) (string, error) {
	logf("Pulling image " + j.appImage)
	if err := Stream(ctx, nil, logf, "docker", "pull", j.appImage); err != nil {
		return "", failure{err: errors.New("could not download the image"), hint: "Check the image name and tag, and that the registry is public."}
	}
	image := fmt.Sprintf("deplo/%s:%d%s", j.slug, j.id, e.Suffix())
	if _, err := Output(ctx, "docker", "tag", j.appImage, image); err != nil {
		return "", err
	}
	e.exec(`UPDATE deployments SET commit_message=$2 WHERE id=$1`, j.id, j.appImage)
	return image, nil
}

// Clone fetches the newest commit of a repository into dir, using the GitHub token for github.com.
func (e *Engine) Clone(ctx context.Context, repository, branch, dir string, logf func(string)) error {
	env := []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https"}
	config := [][2]string{{"credential.helper", ""}}
	if u, err := url.Parse(repository); err == nil && strings.EqualFold(u.Host, "github.com") {
		if token := e.GitHubToken(ctx); token != "" {
			auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
			config = append(config, [2]string{"http.https://github.com/.extraheader", "Authorization: Basic " + auth})
		}
	}
	env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(config)))
	for i, kv := range config {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}

	args := []string{"clone", "--depth", "1"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	if err := Stream(ctx, env, logf, "git", append(args, "--", repository, dir)...); err != nil {
		return failure{err: errors.New("could not clone the repository"),
			hint: "Check the URL and branch. For a private repository, connect GitHub in Settings with a token that can read it."}
	}
	return nil
}

// publicEnv writes the variables a front-end build bakes into its files. They are public by design.
func (e *Engine) publicEnv(sealed, root string) error {
	env, err := e.Env(sealed)
	if err != nil {
		return nil
	}
	var lines strings.Builder
	for k, v := range env {
		if strings.HasPrefix(k, "VITE_") || strings.HasPrefix(k, "REACT_APP_") || strings.HasPrefix(k, "NEXT_PUBLIC_") || strings.HasPrefix(k, "PUBLIC_") {
			fmt.Fprintf(&lines, "%s=%s\n", k, v)
		}
	}
	if lines.Len() == 0 {
		return nil
	}
	// os.Root refuses to write through a link that leaves the clone.
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.WriteFile(".env.production.local", []byte(lines.String()), 0o600)
}

// fetch clones the application's repository and records which commit is being built.
func (e *Engine) fetch(ctx context.Context, j job, dir string, logf func(string)) error {
	logf("Cloning " + j.repo)
	if err := e.Clone(ctx, j.repo, j.branch, dir, logf); err != nil {
		return err
	}
	info, err := Output(ctx, "git", "-C", dir, "log", "-1", "--format=%H%n%s")
	if err != nil {
		return err
	}
	sha, message, _ := strings.Cut(info, "\n")
	e.exec(`UPDATE deployments SET commit_sha=$2, commit_message=$3 WHERE id=$1`, j.id, sha, message)
	return nil
}

func (e *Engine) build(ctx context.Context, j job, logf func(string)) (string, error) {
	if j.appImage != "" {
		return e.pull(ctx, j, logf)
	}
	dir, err := os.MkdirTemp("", "deplo-build-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if err := e.fetch(ctx, j, src, logf); err != nil {
		return "", err
	}

	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return "", err
	}
	file, err := filepath.EvalSymlinks(filepath.Join(root, j.dockerfile))
	rel, relErr := filepath.Rel(root, file)
	if err != nil || relErr != nil || !filepath.IsLocal(rel) {
		plan, err := Analyze(root, j.dockerfile, "")
		if err != nil {
			return "", err
		}
		if plan.Generated == "" {
			return "", failure{err: fmt.Errorf("no Dockerfile found at %s in the repository", j.dockerfile),
				hint: "Add a Dockerfile to the repository or change the Dockerfile path in the application settings."}
		}
		logf("No Dockerfile found. This looks like " + plan.Framework + ", so DEPLO will build it with:")
		for _, line := range strings.Split(strings.TrimSpace(plan.Generated), "\n") {
			logf("    " + line)
		}
		// The repository history must not end up inside the image.
		if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
			return "", err
		}
		if err := e.publicEnv(j.env, root); err != nil {
			return "", err
		}
		file = filepath.Join(dir, "Dockerfile.generated")
		if err := os.WriteFile(file, []byte(plan.Generated), 0o600); err != nil {
			return "", err
		}
	}

	image := fmt.Sprintf("deplo/%s:%d%s", j.slug, j.id, e.Suffix())
	logf("Building image " + image)
	err = Stream(ctx, nil, logf, "docker", "build", "--progress=plain",
		"--label", "deplo.app="+strconv.FormatInt(j.appID, 10), "-t", image, "-f", file, root)
	if err != nil {
		return "", failure{err: errors.New("the Docker build failed"),
			hint: "Find the first ERROR line in the build log. Running docker build locally usually reproduces it."}
	}
	return image, nil
}

func (e *Engine) start(ctx context.Context, j job, container string, logf func(string)) error {
	env, err := e.Env(j.env)
	if err != nil {
		return failure{err: errors.New("could not decrypt environment variables"), hint: "The secret key changed. Save the variables again."}
	}
	if _, ok := env["PORT"]; !ok {
		env["PORT"] = strconv.Itoa(j.port)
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

	args := []string{"run", "-d", "--name", container,
		"--label", "deplo.app=" + strconv.FormatInt(j.appID, 10), "--label", "deplo.managed=true",
		"--restart", "unless-stopped", "--memory", fmt.Sprintf("%dm", j.memoryMB), "--security-opt", "no-new-privileges",
		"--log-opt", "max-size=10m", "--log-opt", "max-file=3", "--env-file", file.Name()}
	if e.Network != "" {
		args = append(args, "--network", e.Network)
	} else {
		args = append(args, "-p", fmt.Sprintf("127.0.0.1::%d", j.port))
	}
	for _, path := range j.volumes {
		name := volumeName(j.slug, path) + e.Suffix()
		if _, err := Output(ctx, "docker", "volume", "create", "--label", "deplo.app="+strconv.FormatInt(j.appID, 10), name); err != nil {
			return failure{err: fmt.Errorf("could not create storage for %s: %w", path, err)}
		}
		args = append(args, "-v", name+":"+path)
		logf("Keeping files in " + path)
	}
	e.warnUnsaved(ctx, j, logf)
	logf("Starting container " + container)
	if _, err := Output(ctx, "docker", append(args, j.image)...); err != nil {
		return failure{err: fmt.Errorf("could not start the container: %w", err), hint: "Check that the image defines a start command."}
	}
	return e.waitHealthy(ctx, j, container, logf)
}

// waitHealthy returns once the container answers on its port.
func (e *Engine) waitHealthy(ctx context.Context, j job, container string, logf func(string)) error {
	addr, err := e.Upstream(ctx, container, j.port)
	if err != nil {
		return failure{err: errors.New("the container stopped immediately"), hint: "Read the container output below for the cause."}
	}
	logf(fmt.Sprintf("Waiting for a response on port %d%s", j.port, j.health))
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for deadline := time.Now().Add(time.Duration(j.healthTimeout) * time.Second); time.Now().Before(deadline); {
		state, err := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}} {{.RestartCount}}", container)
		if err != nil || state != "true 0" {
			return failure{err: errors.New("the application exited during startup"),
				hint: "Read the container output below. Missing environment variables are a common cause."}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+j.health, nil)
		if err != nil {
			return err
		}
		if res, err := client.Do(req); err == nil {
			res.Body.Close()
			if res.StatusCode < 500 {
				logf(fmt.Sprintf("Health check passed (HTTP %d)", res.StatusCode))
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return failure{err: fmt.Errorf("the health check did not pass within %d seconds", j.healthTimeout),
		hint: fmt.Sprintf("Make sure the app listens on 0.0.0.0:%d (not localhost) and that %s does not return a server error.", j.port, j.health)}
}

func volumeName(slug, path string) string {
	return "deplo-" + slug + "-" + secret.Hash(path)[:8]
}

// warnUnsaved points out folders the image expects to keep that are not in the storage settings.
func (e *Engine) warnUnsaved(ctx context.Context, j job, logf func(string)) {
	out, err := Output(ctx, "docker", "image", "inspect", "--format", "{{json .Config.Volumes}}", j.image)
	var declared map[string]any
	if err != nil || json.Unmarshal([]byte(out), &declared) != nil {
		return
	}
	for path := range declared {
		if !slices.Contains(j.volumes, path) {
			logf("Warning: this image stores data in " + path + ". Add it under Settings, Storage, or it is lost on the next deployment.")
		}
	}
}

// Upstream returns the address at which DEPLO can reach a container.
func (e *Engine) Upstream(ctx context.Context, container string, port int) (string, error) {
	if e.Network != "" {
		return fmt.Sprintf("%s:%d", container, port), nil
	}
	out, err := Output(ctx, "docker", "port", container, fmt.Sprintf("%d/tcp", port))
	if err != nil {
		return "", err
	}
	addr, _, _ := strings.Cut(out, "\n")
	if addr == "" {
		return "", errors.New("container has no published port")
	}
	return addr, nil
}

// RemoveApp deletes every container and image belonging to an application.
func (e *Engine) RemoveApp(ctx context.Context, appID int64, slug string) error {
	// The names come from this installation's records, so another one on the same host is left alone.
	containers, err := e.containers(ctx, appID)
	if err != nil {
		return err
	}
	for _, name := range containers {
		if _, err := Output(ctx, "docker", "rm", "-f", name); err != nil {
			return err
		}
	}
	images, err := e.recorded(ctx, appID, `SELECT image FROM deployments WHERE app_id=$1
		UNION SELECT m->>'image' FROM deployments, jsonb_array_elements(stack) m WHERE app_id=$1 AND (m->>'built')::boolean`,
		"images", "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil {
		return err
	}
	for _, image := range images {
		_, _ = Output(ctx, "docker", "rmi", image)
	}
	_, _ = Output(ctx, "docker", "network", "rm", e.appNetwork(appID))
	// Local backup files go with the application; copies in off-server storage are left in place.
	if err := os.RemoveAll(filepath.Join(e.BackupDir, e.appBackupFolder(appID))); err != nil {
		return err
	}
	filter := "label=deplo.app=" + strconv.FormatInt(appID, 10)
	volumes, err := Output(ctx, "docker", "volume", "ls", "--filter", filter, "--format", "{{.Name}}")
	if err != nil {
		return err
	}
	for _, name := range strings.Fields(volumes) {
		if strings.HasPrefix(name, "deplo-"+slug+"-") && strings.HasSuffix(name, e.Suffix()) {
			if _, err := Output(ctx, "docker", "volume", "rm", name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) Env(sealed string) (map[string]string, error) {
	env := map[string]string{}
	if sealed == "" {
		return env, nil
	}
	plain, err := e.Box.Open(sealed)
	if err != nil {
		return nil, err
	}
	return env, json.Unmarshal([]byte(plain), &env)
}

func (e *Engine) GitHubToken(ctx context.Context) string {
	var sealed string
	if e.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='github_token'`).Scan(&sealed) != nil {
		return ""
	}
	token, _ := e.Box.Open(sealed)
	return token
}

func (e *Engine) Activity(appID int64, appName, message string) {
	e.exec(`INSERT INTO activity (app_id, app_name, message) VALUES ((SELECT id FROM apps WHERE id=$1), $2, $3)`, appID, appName, message)
}

func (e *Engine) remove(container string) {
	_, _ = Output(context.Background(), "docker", "stop", "--time", "10", container)
	_, _ = Output(context.Background(), "docker", "rm", "-f", container)
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func (e *Engine) line(id int64, line string) {
	line = ansi.ReplaceAllString(line, "")
	// A single enormous line, such as a dumped SQL file, would make the log unreadable.
	if len(line) > 4000 {
		line = strings.ToValidUTF8(line[:4000], "") + " … (line shortened)"
	}
	e.exec(`INSERT INTO logs (deployment_id, line) VALUES ($1, $2)`, id, line)
}

// exec writes bookkeeping that must be saved even after a deployment is cancelled.
func (e *Engine) exec(sql string, args ...any) {
	if _, err := e.DB.Exec(context.Background(), sql, args...); err != nil {
		log.Printf("database write failed: %v", err)
	}
}
