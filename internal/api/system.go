package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/deploy"
)

type event struct {
	ID      int64     `json:"id"`
	AppID   *int64    `json:"appId"`
	AppName string    `json:"appName"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

func (s *Server) events(ctx context.Context, limit int) ([]event, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, app_id, app_name, message, at FROM activity ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[event])
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) error {
	events, err := s.events(r.Context(), 200)
	if err != nil {
		return err
	}
	return reply(w, 200, events)
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	apps, err := s.apps(ctx, nil, nil)
	if err != nil {
		return err
	}
	recent, err := s.deployments(ctx, `ORDER BY d.id DESC LIMIT 8`)
	if err != nil {
		return err
	}
	events, err := s.events(ctx, 8)
	if err != nil {
		return err
	}
	dockerCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// An empty version tells the interface that Docker is unreachable.
	version, _ := deploy.Output(dockerCtx, "docker", "version", "--format", "{{.Server.Version}}")
	return reply(w, 200, map[string]any{"apps": apps, "deployments": recent, "activity": events, "docker": version, "appUrl": s.AppURL})
}

type usage struct {
	Name   string `json:"name"`
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// resources is separate from overview because docker stats takes a couple of seconds.
func (s *Server) resources(w http.ResponseWriter, r *http.Request) error {
	up, err := running(r.Context())
	if err != nil {
		return apiError{http.StatusBadGateway, "Docker is unreachable."}
	}
	list := []usage{}
	if len(up) > 0 {
		args := []string{"stats", "--no-stream", "--format", "{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}"}
		for name := range up {
			args = append(args, name)
		}
		out, err := deploy.Output(r.Context(), "docker", args...)
		if err != nil {
			return apiError{http.StatusBadGateway, "Docker could not report resource usage."}
		}
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Split(line, "\t"); len(f) == 3 {
				list = append(list, usage{f[0], f[1], f[2]})
			}
		}
	}
	return reply(w, 200, list)
}

func githubGet(ctx context.Context, token, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return apiError{http.StatusBadGateway, "Could not reach GitHub. Try again."}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return bad("GitHub rejected the token. Create a new one and connect again.")
	case res.StatusCode != http.StatusOK:
		return apiError{http.StatusBadGateway, fmt.Sprintf("GitHub returned HTTP %d. Check the token permissions.", res.StatusCode)}
	}
	return json.NewDecoder(res.Body).Decode(v)
}

func (s *Server) githubStatus(w http.ResponseWriter, r *http.Request) error {
	var login string
	err := s.DB.QueryRow(r.Context(), `SELECT value FROM settings WHERE key='github_login'`).Scan(&login)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	return reply(w, 200, map[string]any{"login": login})
}

func (s *Server) githubConnect(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		return bad("Paste a GitHub token.")
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := githubGet(r.Context(), token, "/user", &user); err != nil {
		return err
	}
	_, err := s.DB.Exec(r.Context(), `INSERT INTO settings VALUES ('github_token', $1), ('github_login', $2)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, s.Engine.Box.Seal(token), user.Login)
	if err != nil {
		return err
	}
	s.Engine.Activity(0, "", "GitHub connected as "+user.Login)
	return reply(w, 200, map[string]string{"login": user.Login})
}

func (s *Server) githubDisconnect(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM settings WHERE key IN ('github_token','github_login')`); err != nil {
		return err
	}
	s.Engine.Activity(0, "", "GitHub disconnected")
	return reply(w, 200, struct{}{})
}

func (s *Server) githubRepos(w http.ResponseWriter, r *http.Request) error {
	token := s.Engine.GitHubToken(r.Context())
	if token == "" {
		return conflict("Connect GitHub first.")
	}
	var repos []struct {
		FullName      string `json:"full_name"`
		CloneURL      string `json:"clone_url"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
	}
	if err := githubGet(r.Context(), token, "/user/repos?per_page=100&sort=pushed", &repos); err != nil {
		return err
	}
	return reply(w, 200, repos)
}
