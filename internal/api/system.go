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
	type day struct {
		Day     string `json:"day"`
		Healthy int    `json:"healthy"`
		Failed  int    `json:"failed"`
	}
	rows, err := s.DB.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), count(d.id) FILTER (WHERE d.status='healthy'),
		count(d.id) FILTER (WHERE d.status='failed')
		FROM generate_series(current_date - 13, current_date, interval '1 day') day
		LEFT JOIN deployments d ON d.created_at >= day AND d.created_at < day + interval '1 day'
		GROUP BY day ORDER BY day`)
	if err != nil {
		return err
	}
	days, err := pgx.CollectRows(rows, pgx.RowToStructByPos[day])
	if err != nil {
		return err
	}
	databases, links, err := s.links(ctx, apps)
	if err != nil {
		return err
	}
	dockerCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// An empty version tells the interface that Docker is unreachable.
	version, _ := deploy.Output(dockerCtx, "docker", "version", "--format", "{{.Server.Version}}")
	return reply(w, 200, map[string]any{"apps": apps, "deployments": recent, "activity": events, "days": days, "links": links, "databases": databases, "docker": version, "appUrl": s.AppURL})
}

type usage struct {
	Name   string `json:"name"`
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
	// AppID or DatabaseID says what the container belongs to, and Service which part of a Compose application it is.
	AppID      int64  `json:"appId"`
	DatabaseID int64  `json:"databaseId"`
	Owner      string `json:"owner"`
	Service    string `json:"service"`
}

// ownContainers describes the containers this installation expects to be running, keyed by name.
func (s *Server) ownContainers(ctx context.Context) (map[string]usage, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.id, 0, a.name, COALESCE(m->>'name', ''), COALESCE(m->>'container', d.container)
		FROM apps a JOIN deployments d ON d.id=a.current_deployment_id LEFT JOIN jsonb_array_elements(d.stack) m ON true
		UNION ALL SELECT 0, id, name, '', slug FROM databases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	own := map[string]usage{}
	for rows.Next() {
		var u usage
		if err := rows.Scan(&u.AppID, &u.DatabaseID, &u.Owner, &u.Service, &u.Name); err != nil {
			return nil, err
		}
		if u.DatabaseID != 0 {
			u.Name = deploy.Database{Slug: u.Name}.Container()
		}
		own[u.Name] = u
	}
	return own, rows.Err()
}

// resources is separate from overview because docker stats takes a couple of seconds.
func (s *Server) resources(w http.ResponseWriter, r *http.Request) error {
	// The background sampler keeps this recent, so pages do not wait for docker stats.
	value, err := s.refresh(r.Context(), sampleEvery+5*time.Second)
	if err != nil {
		return err
	}
	return reply(w, 200, value)
}

// refresh measures unless the last measurement is younger than maxAge, and records it in the history.
func (s *Server) refresh(ctx context.Context, maxAge time.Duration) (map[string]any, error) {
	s.measured.Lock()
	defer s.measured.Unlock()
	if time.Since(s.measured.at) > maxAge {
		value, err := s.measure(ctx)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		s.measured.history = addSample(s.measured.history, now, value["containers"].([]usage))
		value["history"] = s.measured.history
		s.measured.value, s.measured.at = value, now
	}
	return s.measured.value, nil
}

func (s *Server) measure(ctx context.Context) (map[string]any, error) {
	own, err := s.ownContainers(ctx)
	if err != nil {
		return nil, err
	}
	unreachable := apiError{http.StatusBadGateway, "Docker is unreachable."}
	host, err := deploy.Output(ctx, "docker", "info", "--format", "{{.NCPU}} {{.MemTotal}}")
	if err != nil {
		return nil, unreachable
	}
	var cpus int
	var memory int64
	if _, err := fmt.Sscan(host, &cpus, &memory); err != nil {
		return nil, err
	}
	names, err := deploy.Output(ctx, "docker", "ps", "--format", "{{.Names}}")
	if err != nil {
		return nil, unreachable
	}
	args := []string{"stats", "--no-stream", "--format", "{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}"}
	found := 0
	for _, name := range strings.Fields(names) {
		if _, ok := own[name]; ok {
			args = append(args, name)
			found++
		}
	}
	list := []usage{}
	// Without names, docker stats would report every container on the host.
	if found > 0 {
		out, err := deploy.Output(ctx, "docker", args...)
		if err != nil {
			return nil, apiError{http.StatusBadGateway, "Docker could not report resource usage."}
		}
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Split(line, "\t"); len(f) == 3 {
				u := own[f[0]]
				u.CPU, u.Memory = f[1], f[2]
				list = append(list, u)
			}
		}
	}
	return map[string]any{"cpus": cpus, "memory": memory, "containers": list}, nil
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
