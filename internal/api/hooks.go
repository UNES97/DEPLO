package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/UNES97/DEPLO/internal/deploy"
	"github.com/UNES97/DEPLO/internal/secret"
)

// webhook returns the secret GitHub signs its requests with, creating it on first use.
func (s *Server) webhook(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var sealed string
	err = s.DB.QueryRow(r.Context(), `UPDATE apps SET webhook_secret=CASE WHEN webhook_secret='' THEN $2 ELSE webhook_secret END
		WHERE id=$1 RETURNING webhook_secret`, id, s.Engine.Box.Seal(secret.Token())).Scan(&sealed)
	if err != nil {
		return err
	}
	plain, err := s.Engine.Box.Open(sealed)
	if err != nil {
		return conflict("The secret key has changed. Delete and recreate the webhook.")
	}
	return reply(w, 200, map[string]string{"path": fmt.Sprintf("/api/hooks/%d", id), "secret": plain})
}

func validSignature(secret string, body []byte, header string) bool {
	sent, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if err != nil || secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(sent, mac.Sum(nil))
}

type hookPayload struct {
	Ref        string `json:"ref"`
	Deleted    bool   `json:"deleted"`
	Action     string `json:"action"`
	Number     int    `json:"number"`
	Repository struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
	} `json:"repository"`
	PullRequest struct {
		Head struct {
			Ref  string `json:"ref"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
	} `json:"pull_request"`
}

// hook handles push and pull_request events. It is public: the signature is the authentication.
func (s *Server) hook(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return bad("The payload is too large.")
	}
	var sealed string
	err = s.DB.QueryRow(r.Context(), `SELECT webhook_secret FROM apps WHERE id=$1 AND preview_of IS NULL`, id).Scan(&sealed)
	if err != nil {
		return err
	}
	key, err := s.Engine.Box.Open(sealed)
	if err != nil || !validSignature(key, body, r.Header.Get("X-Hub-Signature-256")) {
		return apiError{http.StatusUnauthorized, "The signature does not match."}
	}
	var p hookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return bad("Send the webhook as application/json.")
	}
	apps, err := s.apps(r.Context(), &id, nil)
	if err != nil {
		return err
	}
	if len(apps) == 0 {
		return notFound
	}
	app := apps[0]

	result := "ignored"
	switch r.Header.Get("X-GitHub-Event") {
	case "ping":
		result = "connected"
	case "push":
		branch := app.Branch
		if branch == "" {
			branch = p.Repository.DefaultBranch
		}
		if app.AutoDeploy && !p.Deleted && p.Ref == "refs/heads/"+branch {
			if err := s.queue(r.Context(), app.ID, app.Name, "push"); err != nil {
				return err
			}
			result = "deploying"
		}
	case "pull_request":
		result, err = s.preview(r.Context(), app, p)
		if err != nil {
			return err
		}
	}
	return reply(w, 200, map[string]string{"result": result})
}

// queue adds a deployment. One that is already waiting will build the newest commit, so it is enough.
func (s *Server) queue(ctx context.Context, appID int64, name, trigger string) error {
	var id int64
	err := s.DB.QueryRow(ctx, `INSERT INTO deployments (app_id, trigger) VALUES ($1, $2) RETURNING id`, appID, trigger).Scan(&id)
	if uniqueViolation(err, "deployments_one_queued") {
		return nil
	} else if err != nil {
		return err
	}
	s.Engine.Activity(appID, name, fmt.Sprintf("Deployment #%d queued by a push", id))
	s.Engine.Wake()
	return nil
}

func (s *Server) preview(ctx context.Context, app appView, p hookPayload) (string, error) {
	var existing int64
	found := s.DB.QueryRow(ctx, `SELECT id FROM apps WHERE preview_of=$1 AND preview_pr=$2`, app.ID, p.Number).Scan(&existing) == nil

	switch p.Action {
	case "closed":
		if !found {
			return "ignored", nil
		}
		if err := s.removeApp(ctx, existing); err != nil {
			return "", err
		}
		s.Engine.Activity(app.ID, app.Name, fmt.Sprintf("Preview for pull request #%d removed", p.Number))
		return "removed", nil

	case "opened", "reopened", "synchronize":
		// Building a fork would run a stranger's code on this server.
		if !app.Previews || p.PullRequest.Head.Repo.FullName != p.Repository.FullName {
			return "ignored", nil
		}
		slug := app.Slug
		if len(slug) > 30 {
			slug = strings.TrimRight(slug[:30], "-")
		}
		name := fmt.Sprintf("%s PR %d", app.Name, p.Number)
		candidate := app.App
		candidate.Name, candidate.Branch, candidate.Domain, candidate.Volumes = "preview", p.PullRequest.Head.Ref, "", nil
		if err := candidate.Normalize(); err != nil {
			return "ignored", nil
		}
		if !found {
			err := s.DB.QueryRow(ctx, `INSERT INTO apps (name, slug, repo_url, branch, dockerfile, port, health_path, memory_mb,
				health_timeout, env, preview_of, preview_pr, compose_file, compose_service)
				SELECT $2, $3, repo_url, $4, dockerfile, port, health_path, memory_mb, health_timeout,
					CASE WHEN preview_env THEN env ELSE '' END, id, $5, compose_file, compose_service FROM apps WHERE id=$1 RETURNING id`,
				app.ID, name, deploy.Slug(fmt.Sprintf("%s-pr-%d", slug, p.Number)), candidate.Branch, p.Number).Scan(&existing)
			if err != nil {
				return "", s.saveError(err)
			}
		}
		return "deploying preview", s.queue(ctx, existing, name, "push")
	}
	return "ignored", nil
}
