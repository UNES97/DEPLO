package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/UNES97/DEPLO/internal/deploy"
)

// inspect reads a repository before anything is created, to fill in the settings for the user.
func (s *Server) inspect(w http.ResponseWriter, r *http.Request) error {
	var in deploy.App
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Name, in.Port, in.Image = "inspect", 1, ""
	composeFile := strings.TrimSpace(in.ComposeFile)
	in.ComposeFile = ""
	if err := in.Normalize(); err != nil {
		return bad(err.Error())
	}
	if composeFile != "" && !filepath.IsLocal(composeFile) {
		return bad("The Compose file must be inside the repository.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "deplo-inspect-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if err := s.Engine.Clone(ctx, in.RepoURL, in.Branch, src, func(string) {}); err != nil {
		return apiError{http.StatusUnprocessableEntity, "Could not read the repository. Check the URL, or connect GitHub if it is private."}
	}
	plan, err := deploy.Analyze(src, in.Dockerfile, composeFile)
	if err != nil {
		return err
	}
	return reply(w, 200, plan)
}

// databaseVariables returns the values a database provides for the variables an application reads.
func (s *Server) databaseVariables(w http.ResponseWriter, r *http.Request) error {
	d, _, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	var in struct {
		Names []string `json:"names"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	return reply(w, 200, map[string]any{"values": d.Variables(in.Names)})
}

// applyFix makes the change suggested by a diagnosis and deploys again.
func (s *Server) applyFix(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Value string `json:"value"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	d, err := s.deployment(r.Context(), id)
	if err != nil {
		return err
	}
	fix := d.Diagnosis
	if fix == nil || fix.Fix == "" || fix.Fix == "database" {
		return conflict("There is nothing to apply for this deployment.")
	}
	value := strings.TrimSpace(in.Value)
	if value == "" {
		value = fix.Value
	}
	switch fix.Fix {
	case "port", "memory", "timeout":
		n, err := strconv.Atoi(value)
		column, min, max := "port", 1, 65535
		if fix.Fix == "memory" {
			column, min, max = "memory_mb", 64, 65536
		} else if fix.Fix == "timeout" {
			column, min, max = "health_timeout", 5, 600
		}
		if err != nil || n < min || n > max {
			return bad("Enter a number in the allowed range.")
		}
		if _, err := s.DB.Exec(r.Context(), `UPDATE apps SET `+column+`=$2 WHERE id=$1`, d.AppID, n); err != nil {
			return err
		}
	case "env":
		if value == "" {
			return bad("Enter a value for " + fix.Name + ".")
		}
		env, err := s.env(r.Context(), d.AppID)
		if err != nil {
			return err
		}
		env[fix.Name] = value
		if err := s.saveEnv(r.Context(), d.AppID, env); err != nil {
			return err
		}
	}

	var next int64
	err = s.DB.QueryRow(r.Context(), `INSERT INTO deployments (app_id) VALUES ($1) RETURNING id`, d.AppID).Scan(&next)
	if uniqueViolation(err, "deployments_one_queued") {
		return conflict(alreadyRunning)
	} else if err != nil {
		return err
	}
	s.Engine.Activity(d.AppID, d.AppName, "Deployment #"+strconv.FormatInt(next, 10)+" queued with a suggested fix")
	s.Engine.Wake()
	return reply(w, 202, map[string]int64{"id": next})
}
