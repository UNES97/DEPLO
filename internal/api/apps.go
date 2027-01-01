package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/deploy"
)

type appView struct {
	deploy.App
	ID        int64       `json:"id"`
	Slug      string      `json:"slug"`
	URL       string      `json:"url"`
	Status    string      `json:"status"`
	PreviewOf *int64      `json:"previewOf"`
	PreviewPR int         `json:"previewPr"`
	Current   *deployment `json:"current"`
	Latest    *deployment `json:"latest"`
	// History is the outcome of recent deployments, oldest first.
	History []outcome `json:"history"`
	// Services names the parts of a live Compose release.
	Services []string `json:"services"`
	// DataServices are the ones that hold a database DEPLO can back up.
	DataServices []string `json:"dataServices"`
}

type outcome struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type deployment struct {
	ID            int64      `json:"id"`
	AppID         int64      `json:"appId"`
	AppName       string     `json:"appName"`
	Status        string     `json:"status"`
	Trigger       string     `json:"trigger"`
	CommitSHA     string     `json:"commitSha"`
	CommitMessage string     `json:"commitMessage"`
	Error         string     `json:"error"`
	Hint          string     `json:"hint"`
	Live          bool       `json:"live"`
	ImageRemoved  bool       `json:"imageRemoved"`
	CreatedAt     time.Time  `json:"createdAt"`
	StartedAt     *time.Time `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt"`
	// Diagnosis explains a failure when its cause was recognised.
	Diagnosis *deploy.Diagnosis `json:"diagnosis"`
	// Compose releases cannot be rolled back to.
	Compose bool `json:"compose"`
}

const deploymentSelect = `SELECT d.id, d.app_id, a.name, d.status, d.trigger, d.commit_sha, d.commit_message,
	d.error, d.hint, a.current_deployment_id IS NOT DISTINCT FROM d.id, d.image_removed,
	d.created_at, d.started_at, d.finished_at, d.diagnosis, d.stack IS NOT NULL
	FROM deployments d JOIN apps a ON a.id=d.app_id `

func (s *Server) deployments(ctx context.Context, where string, args ...any) ([]deployment, error) {
	rows, err := s.DB.Query(ctx, deploymentSelect+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[deployment])
}

// running returns the names of DEPLO containers that are currently up.
func running(ctx context.Context) (map[string]bool, error) {
	out, err := deploy.Output(ctx, "docker", "ps", "--filter", "label=deplo.managed=true", "--filter", "status=running", "--format", "{{.Names}}")
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, name := range strings.Fields(out) {
		set[name] = true
	}
	return set, nil
}

// appURL is the address to show for an application: its own domain when it has one.
func (s *Server) appURL(slug, domain string) string {
	switch {
	case domain == "":
		return strings.ReplaceAll(s.AppURL, "{slug}", slug)
	case s.HTTPS:
		return "https://" + domain
	}
	return strings.ReplaceAll(s.AppURL, "{slug}."+s.BaseDomain, domain)
}

// apps lists applications, leaving out pull request previews unless they are asked for.
func (s *Server) apps(ctx context.Context, id, previewsOf *int64) ([]appView, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.name, a.slug, a.repo_url, a.branch, a.dockerfile, a.port, a.health_path,
		a.memory_mb, a.health_timeout, a.image, a.volumes, a.domain, a.auto_deploy, a.previews, a.preview_env,
		a.compose_file, a.compose_service, a.preview_of, a.preview_pr, a.stopped, COALESCE(c.container, ''), COALESCE(c.stack, '[]')
		FROM apps a LEFT JOIN deployments c ON c.id=a.current_deployment_id
		WHERE CASE WHEN $1::bigint IS NOT NULL THEN a.id=$1
		           WHEN $2::bigint IS NOT NULL THEN a.preview_of=$2
		           ELSE a.preview_of IS NULL END
		ORDER BY a.name`, id, previewsOf)
	if err != nil {
		return nil, err
	}
	containers := map[int64][]string{}
	stopped := map[int64]bool{}
	apps := []appView{}
	for rows.Next() {
		var a appView
		var container string
		var members []deploy.Member
		var isStopped bool
		if err := rows.Scan(&a.ID, &a.Name, &a.Slug, &a.RepoURL, &a.Branch, &a.Dockerfile, &a.Port, &a.HealthPath,
			&a.MemoryMB, &a.HealthTimeout, &a.Image, &a.Volumes, &a.Domain, &a.AutoDeploy, &a.Previews, &a.PreviewEnv,
			&a.ComposeFile, &a.Service, &a.PreviewOf, &a.PreviewPR, &isStopped, &container, &members); err != nil {
			return nil, err
		}
		containers[a.ID], stopped[a.ID] = []string{container}, isStopped
		a.Services, a.DataServices = []string{}, []string{}
		if len(members) > 0 {
			containers[a.ID] = nil
			for _, m := range members {
				containers[a.ID] = append(containers[a.ID], m.Container)
				a.Services = append(a.Services, m.Name)
				if deploy.ServiceEngine(m) != "" {
					a.DataServices = append(a.DataServices, m.Name)
				}
			}
		}
		a.URL = s.appURL(a.Slug, a.Domain)
		apps = append(apps, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// A Docker outage must not hide the application list.
	up, dockerErr := running(ctx)
	for i := range apps {
		a := &apps[i]
		list, err := s.deployments(ctx, `WHERE d.app_id=$1 AND (d.id=a.current_deployment_id
			OR d.id=(SELECT max(id) FROM deployments WHERE app_id=$1)) ORDER BY d.id DESC`, a.ID)
		if err != nil {
			return nil, err
		}
		history, err := s.DB.Query(ctx, `SELECT id, status FROM (
			SELECT id, status FROM deployments WHERE app_id=$1 ORDER BY id DESC LIMIT 16) recent ORDER BY id`, a.ID)
		if err != nil {
			return nil, err
		}
		if a.History, err = pgx.CollectRows(history, pgx.RowToStructByPos[outcome]); err != nil {
			return nil, err
		}
		for j := range list {
			if j == 0 {
				a.Latest = &list[j]
			}
			if list[j].Live {
				a.Current = &list[j]
			}
		}
		switch {
		case a.Latest != nil && a.Latest.FinishedAt == nil:
			a.Status = a.Latest.Status
		case a.Current != nil && dockerErr != nil:
			a.Status = "unknown"
		case a.Current != nil && !slices.ContainsFunc(containers[a.ID], func(c string) bool { return !up[c] }):
			a.Status = "healthy"
		case a.Current != nil && stopped[a.ID]:
			a.Status = "stopped"
		case a.Current != nil:
			a.Status = "down"
		case a.Latest != nil:
			a.Status = a.Latest.Status
		default:
			a.Status = "not deployed"
		}
	}
	return apps, nil
}

func (s *Server) app(r *http.Request) (*appView, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	apps, err := s.apps(r.Context(), &id, nil)
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, notFound
	}
	return &apps[0], nil
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) error {
	apps, err := s.apps(r.Context(), nil, nil)
	if err != nil {
		return err
	}
	return reply(w, 200, apps)
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	list, err := s.deployments(r.Context(), `WHERE d.app_id=$1 ORDER BY d.id DESC LIMIT 50`, app.ID)
	if err != nil {
		return err
	}
	previews, err := s.apps(r.Context(), nil, &app.ID)
	if err != nil {
		return err
	}
	return reply(w, 200, map[string]any{"app": app, "deployments": list, "previews": previews})
}

func (s *Server) saveError(err error) error {
	switch {
	case uniqueViolation(err, "apps_slug_key"):
		return conflict("An application with a similar name already exists.")
	case uniqueViolation(err, "apps_domain"):
		return conflict("Another application already uses that domain.")
	}
	return err
}

func (s *Server) checkDomain(domain string) error {
	if domain != "" && (domain == s.PanelDomain || domain == s.BaseDomain || strings.HasSuffix(domain, "."+s.BaseDomain)) {
		return bad("That domain is reserved by DEPLO. Use a domain of your own.")
	}
	return nil
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) error {
	var in deploy.App
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := in.Normalize(); err != nil {
		return bad(err.Error())
	}
	if err := s.checkDomain(in.Domain); err != nil {
		return err
	}
	var id int64
	err := s.DB.QueryRow(r.Context(), `INSERT INTO apps (name, slug, repo_url, branch, dockerfile, port, health_path, memory_mb,
		health_timeout, image, volumes, domain, auto_deploy, previews, preview_env, compose_file, compose_service)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
		in.Name, deploy.Slug(in.Name), in.RepoURL, in.Branch, in.Dockerfile, in.Port, in.HealthPath, in.MemoryMB,
		in.HealthTimeout, in.Image, in.Volumes, in.Domain, in.AutoDeploy, in.Previews, in.PreviewEnv, in.ComposeFile, in.Service).Scan(&id)
	if err != nil {
		return s.saveError(err)
	}
	s.Engine.Activity(id, in.Name, "Application created")
	return reply(w, 201, map[string]int64{"id": id})
}

// updateApp keeps the slug, so the application URL stays stable after a rename.
// A changed port applies to the next build; the live deployment keeps the port it was started with.
func (s *Server) updateApp(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	var in deploy.App
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := in.Normalize(); err != nil {
		return bad(err.Error())
	}
	if err := s.checkDomain(in.Domain); err != nil {
		return err
	}
	_, err = s.DB.Exec(r.Context(), `UPDATE apps SET name=$2, repo_url=$3, branch=$4, dockerfile=$5, port=$6, health_path=$7,
		memory_mb=$8, health_timeout=$9, image=$10, volumes=$11, domain=$12, auto_deploy=$13, previews=$14, preview_env=$15,
		compose_file=$16, compose_service=$17
		WHERE id=$1`,
		app.ID, in.Name, in.RepoURL, in.Branch, in.Dockerfile, in.Port, in.HealthPath, in.MemoryMB,
		in.HealthTimeout, in.Image, in.Volumes, in.Domain, in.AutoDeploy, in.Previews, in.PreviewEnv, in.ComposeFile, in.Service)
	if err != nil {
		return s.saveError(err)
	}
	s.Engine.Activity(app.ID, in.Name, "Settings updated")
	return reply(w, 200, struct{}{})
}

// removeApp deletes an application and its previews, with their containers, images and storage.
func (s *Server) removeApp(ctx context.Context, id int64) error {
	rows, err := s.DB.Query(ctx, `SELECT id, slug FROM apps WHERE id=$1 OR preview_of=$1 ORDER BY preview_of NULLS LAST`, id)
	if err != nil {
		return err
	}
	type target struct {
		ID   int64
		Slug string
	}
	targets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[target])
	if err != nil {
		return err
	}
	for _, t := range targets {
		active, err := s.DB.Query(ctx, `SELECT id FROM deployments WHERE app_id=$1 AND finished_at IS NULL`, t.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(active, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, d := range ids {
			if _, err := s.Engine.Cancel(ctx, d); err != nil {
				return err
			}
		}
		if err := s.Engine.RemoveApp(ctx, t.ID, t.Slug); err != nil {
			return apiError{http.StatusBadGateway, "Docker could not remove the containers: " + err.Error()}
		}
		if _, err := s.DB.Exec(ctx, `DELETE FROM apps WHERE id=$1`, t.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	if app.Latest != nil && app.Latest.FinishedAt == nil {
		return conflict("Cancel the running deployment before deleting this application.")
	}
	if err := s.removeApp(r.Context(), app.ID); err != nil {
		return err
	}
	s.Engine.Activity(0, app.Name, "Application deleted")
	return reply(w, 200, struct{}{})
}

func (s *Server) control(action string) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		app, err := s.app(r)
		if err != nil {
			return err
		}
		if app.Latest != nil && app.Latest.FinishedAt == nil {
			return conflict("Wait for the running deployment to finish first.")
		}
		if err := s.Engine.Control(r.Context(), app.ID, action); err != nil {
			return conflict(strings.ToUpper(err.Error()[:1]) + err.Error()[1:])
		}
		return reply(w, 200, struct{}{})
	}
}

// domainStatus helps the user point a domain at this server.
func (s *Server) domainStatus(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	out := map[string]any{"domain": app.Domain, "publicIp": s.PublicIP, "https": s.HTTPS, "addresses": []string{}, "state": "none"}
	if app.Domain != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		addresses, err := net.DefaultResolver.LookupHost(ctx, app.Domain)
		switch {
		case err != nil:
			out["state"] = "unresolved"
		case s.PublicIP == "":
			out["addresses"], out["state"] = addresses, "unverified"
		case slices.Contains(addresses, s.PublicIP):
			out["addresses"], out["state"] = addresses, "ok"
		default:
			out["addresses"], out["state"] = addresses, "elsewhere"
		}
	}
	return reply(w, 200, out)
}

func (s *Server) env(ctx context.Context, appID int64) (map[string]string, error) {
	var sealed string
	if err := s.DB.QueryRow(ctx, `SELECT env FROM apps WHERE id=$1`, appID).Scan(&sealed); err != nil {
		return nil, err
	}
	env, err := s.Engine.Env(sealed)
	if err != nil {
		return nil, conflict("Stored variables cannot be decrypted. The secret key has changed.")
	}
	return env, nil
}

func (s *Server) getEnv(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	env, err := s.env(r.Context(), id)
	if err != nil {
		return err
	}
	return reply(w, 200, env)
}

func (s *Server) saveEnv(ctx context.Context, appID int64, env map[string]string) error {
	if err := deploy.ValidateEnv(env); err != nil {
		return bad(err.Error())
	}
	plain, err := json.Marshal(env)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `UPDATE apps SET env=$2 WHERE id=$1`, appID, s.Engine.Box.Seal(string(plain)))
	return err
}

func (s *Server) putEnv(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	env := map[string]string{}
	if err := decode(r, &env); err != nil {
		return err
	}
	if err := s.saveEnv(r.Context(), app.ID, env); err != nil {
		return err
	}
	s.Engine.Activity(app.ID, app.Name, "Environment variables updated")
	return reply(w, 200, struct{}{})
}
