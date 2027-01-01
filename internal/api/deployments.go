package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/deploy"
)

const alreadyRunning = "A deployment is already waiting to start for this application."

func (s *Server) startDeploy(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	var id int64
	err = s.DB.QueryRow(r.Context(), `INSERT INTO deployments (app_id) VALUES ($1) RETURNING id`, app.ID).Scan(&id)
	if uniqueViolation(err, "deployments_one_queued") {
		return conflict(alreadyRunning)
	} else if err != nil {
		return err
	}
	s.Engine.Activity(app.ID, app.Name, fmt.Sprintf("Deployment #%d queued", id))
	s.Engine.Wake()
	return reply(w, 202, map[string]int64{"id": id})
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) error {
	source, err := pathID(r)
	if err != nil {
		return err
	}
	var id, appID int64
	var name string
	err = s.DB.QueryRow(r.Context(), `WITH created AS (
			INSERT INTO deployments (app_id, trigger, image, port, commit_sha, commit_message)
			SELECT app_id, 'rollback', image, port, commit_sha, commit_message FROM deployments WHERE id=$1 AND status='healthy' AND NOT image_removed AND stack IS NULL
			RETURNING id, app_id)
		SELECT c.id, c.app_id, a.name FROM created c JOIN apps a ON a.id=c.app_id`, source).Scan(&id, &appID, &name)
	if uniqueViolation(err, "deployments_one_queued") {
		return conflict(alreadyRunning)
	} else if errors.Is(err, pgx.ErrNoRows) {
		return conflict("This version can no longer be rolled back to.")
	} else if err != nil {
		return err
	}
	s.Engine.Activity(appID, name, fmt.Sprintf("Rollback to deployment #%d queued as #%d", source, id))
	s.Engine.Wake()
	return reply(w, 202, map[string]int64{"id": id})
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ok, err := s.Engine.Cancel(r.Context(), id)
	if err != nil {
		return err
	}
	if !ok {
		return conflict("This deployment has already finished.")
	}
	return reply(w, 202, struct{}{})
}

func (s *Server) deployment(ctx context.Context, id int64) (*deployment, error) {
	list, err := s.deployments(ctx, `WHERE d.id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, notFound
	}
	return &list[0], nil
}

func (s *Server) getDeployment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	d, err := s.deployment(r.Context(), id)
	if err != nil {
		return err
	}
	return reply(w, 200, d)
}

// sse starts a server-sent event stream and returns a function that writes one event.
func sse(w http.ResponseWriter) func(event string, v any) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	var mu sync.Mutex
	return func(event string, v any) error {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return err
		}
		return rc.Flush()
	}
}

// buildLogs replays the deployment log and follows it until the deployment finishes.
func (s *Server) buildLogs(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.deployment(r.Context(), id); err != nil {
		return err
	}
	send := sse(w)
	var last int64
	for {
		// Read the status first so that no lines written before completion are missed.
		d, err := s.deployment(r.Context(), id)
		if err != nil {
			return nil
		}
		rows, err := s.DB.Query(r.Context(), `SELECT id, line FROM logs WHERE deployment_id=$1 AND id>$2 ORDER BY id`, id, last)
		if err != nil {
			return nil
		}
		var lines []string
		for rows.Next() {
			var line string
			if err := rows.Scan(&last, &line); err != nil {
				return nil
			}
			lines = append(lines, line)
		}
		if len(lines) > 0 && send("lines", lines) != nil {
			return nil
		}
		if send("status", d) != nil || d.FinishedAt != nil {
			_ = send("end", nil)
			return nil
		}
		select {
		case <-r.Context().Done():
			return nil
		case <-time.After(700 * time.Millisecond):
		}
	}
}

// runtimeLogs follows the output of the live container, or of one service of a Compose application.
func (s *Server) runtimeLogs(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var container string
	err = s.DB.QueryRow(r.Context(), `SELECT d.container FROM apps a JOIN deployments d ON d.id=a.current_deployment_id WHERE a.id=$1`, id).Scan(&container)
	if err != nil {
		return conflict("This application has no live deployment yet.")
	}
	if service := r.URL.Query().Get("service"); service != "" {
		members, err := s.Engine.Members(r.Context(), id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(members, func(m deploy.Member) bool { return m.Name == service })
		if i < 0 {
			return notFound
		}
		container = members[i].Container
	}
	send := sse(w)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	_ = send("lines", []string{})
	err = deploy.Stream(ctx, nil, func(line string) {
		if send("lines", []string{strings.ToValidUTF8(line, "?")}) != nil {
			cancel()
		}
	}, "docker", "logs", "--tail", "200", "--follow", container)
	if err != nil && ctx.Err() == nil {
		_ = send("lines", []string{"Could not read container logs: " + err.Error()})
	}
	_ = send("end", nil)
	return nil
}
