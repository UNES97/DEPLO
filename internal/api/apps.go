package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/deploy"
)

type appView struct {
	deploy.App
	ID      int64       `json:"id"`
	Slug    string      `json:"slug"`
	URL     string      `json:"url"`
	Status  string      `json:"status"`
	Current *deployment `json:"current"`
	Latest  *deployment `json:"latest"`
	// History is the outcome of recent deployments, oldest first.
	History []outcome `json:"history"`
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
}

const deploymentSelect = `SELECT d.id, d.app_id, a.name, d.status, d.trigger, d.commit_sha, d.commit_message,
	d.error, d.hint, a.current_deployment_id IS NOT DISTINCT FROM d.id, d.image_removed,
	d.created_at, d.started_at, d.finished_at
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

func (s *Server) apps(ctx context.Context, id *int64) ([]appView, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.name, a.slug, a.repo_url, a.branch, a.dockerfile, a.port, a.health_path,
		a.memory_mb, a.health_timeout, COALESCE(c.container, '')
		FROM apps a LEFT JOIN deployments c ON c.id=a.current_deployment_id
		WHERE $1::bigint IS NULL OR a.id=$1 ORDER BY a.name`, id)
	if err != nil {
		return nil, err
	}
	containers := map[int64]string{}
	apps := []appView{}
	for rows.Next() {
		var a appView
		var container string
		if err := rows.Scan(&a.ID, &a.Name, &a.Slug, &a.RepoURL, &a.Branch, &a.Dockerfile, &a.Port, &a.HealthPath,
			&a.MemoryMB, &a.HealthTimeout, &container); err != nil {
			return nil, err
		}
		containers[a.ID] = container
		a.URL = strings.ReplaceAll(s.AppURL, "{slug}", a.Slug)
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
		rows, err := s.DB.Query(ctx, `SELECT id, status FROM (
			SELECT id, status FROM deployments WHERE app_id=$1 ORDER BY id DESC LIMIT 16) recent ORDER BY id`, a.ID)
		if err != nil {
			return nil, err
		}
		if a.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[outcome]); err != nil {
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
		case a.Current != nil && up[containers[a.ID]]:
			a.Status = "healthy"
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
	apps, err := s.apps(r.Context(), &id)
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, notFound
	}
	return &apps[0], nil
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) error {
	apps, err := s.apps(r.Context(), nil)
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
	return reply(w, 200, map[string]any{"app": app, "deployments": list})
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) error {
	var in deploy.App
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := in.Normalize(); err != nil {
		return bad(err.Error())
	}
	var id int64
	err := s.DB.QueryRow(r.Context(), `INSERT INTO apps (name, slug, repo_url, branch, dockerfile, port, health_path, memory_mb, health_timeout)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		in.Name, deploy.Slug(in.Name), in.RepoURL, in.Branch, in.Dockerfile, in.Port, in.HealthPath, in.MemoryMB, in.HealthTimeout).Scan(&id)
	if uniqueViolation(err, "apps_slug_key") {
		return conflict("An application with a similar name already exists.")
	} else if err != nil {
		return err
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
	_, err = s.DB.Exec(r.Context(), `UPDATE apps SET name=$2, repo_url=$3, branch=$4, dockerfile=$5, port=$6, health_path=$7,
		memory_mb=$8, health_timeout=$9 WHERE id=$1`,
		app.ID, in.Name, in.RepoURL, in.Branch, in.Dockerfile, in.Port, in.HealthPath, in.MemoryMB, in.HealthTimeout)
	if err != nil {
		return err
	}
	s.Engine.Activity(app.ID, in.Name, "Settings updated")
	return reply(w, 200, struct{}{})
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	if app.Latest != nil && app.Latest.FinishedAt == nil {
		return conflict("Cancel the running deployment before deleting this application.")
	}
	if err := s.Engine.RemoveApp(r.Context(), app.ID, app.Slug); err != nil {
		return apiError{http.StatusBadGateway, "Docker could not remove the containers: " + err.Error()}
	}
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM apps WHERE id=$1`, app.ID); err != nil {
		return err
	}
	s.Engine.Activity(0, app.Name, "Application deleted")
	return reply(w, 200, struct{}{})
}

func (s *Server) getEnv(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var sealed string
	if err := s.DB.QueryRow(r.Context(), `SELECT env FROM apps WHERE id=$1`, id).Scan(&sealed); err != nil {
		return err
	}
	env, err := s.Engine.Env(sealed)
	if err != nil {
		return conflict("Stored variables cannot be decrypted. The secret key has changed.")
	}
	return reply(w, 200, env)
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
	if err := deploy.ValidateEnv(env); err != nil {
		return bad(err.Error())
	}
	plain, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE apps SET env=$2 WHERE id=$1`, app.ID, s.Engine.Box.Seal(string(plain))); err != nil {
		return err
	}
	s.Engine.Activity(app.ID, app.Name, "Environment variables updated")
	return reply(w, 200, struct{}{})
}
