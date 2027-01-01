package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/deploy"
)

type backupView struct {
	ID        int64     `json:"id"`
	Size      int64     `json:"size"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"createdAt"`
	// Copied is true when the backup is also in off-server storage.
	Copied    bool   `json:"copied"`
	CopyError string `json:"copyError"`
}

const backupColumns = `SELECT id, size, error, created_at, remote<>'', remote_error FROM backups `

func (s *Server) backups(ctx context.Context, where string, args ...any) ([]backupView, error) {
	rows, err := s.DB.Query(ctx, backupColumns+where+` ORDER BY id DESC`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[backupView])
}

// makeBackup reports a failed dump to the caller. A failed off-server copy is recorded on the backup instead.
func (s *Server) makeBackup(w http.ResponseWriter, r *http.Request, appID int64, t deploy.Target) error {
	if err := s.Engine.Backup(r.Context(), t); err != nil {
		return apiError{http.StatusBadGateway, strings.ToUpper(err.Error()[:1]) + err.Error()[1:]}
	}
	s.Engine.Activity(appID, t.Name, "Database backed up")
	return reply(w, 201, struct{}{})
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) error {
	d, _, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	return s.makeBackup(w, r, 0, d.Target())
}

// serviceTargets returns the database services of an application's live release.
func (s *Server) serviceTargets(ctx context.Context, appID int64, name string) ([]deploy.Target, error) {
	members, err := s.Engine.Members(ctx, appID)
	if err != nil {
		return nil, err
	}
	var targets []deploy.Target
	for _, m := range members {
		if deploy.ServiceEngine(m) != "" {
			targets = append(targets, s.Engine.ServiceTarget(appID, name, m))
		}
	}
	return targets, nil
}

func (s *Server) appBackups(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	targets, err := s.serviceTargets(r.Context(), app.ID, app.Name)
	if err != nil {
		return err
	}
	type service struct {
		Name       string       `json:"name"`
		Engine     string       `json:"engine"`
		Restorable bool         `json:"restorable"`
		Backups    []backupView `json:"backups"`
	}
	services := []service{}
	for _, t := range targets {
		list, err := s.backups(r.Context(), `WHERE app_id=$1 AND service=$2`, app.ID, t.Service)
		if err != nil {
			return err
		}
		services = append(services, service{t.Service, t.Engine, t.Restorable(), list})
	}
	var daily bool
	if err := s.DB.QueryRow(r.Context(), `SELECT backup_daily FROM apps WHERE id=$1`, app.ID).Scan(&daily); err != nil {
		return err
	}
	_, offServer := s.Engine.Storage(r.Context())
	return reply(w, 200, map[string]any{"services": services, "daily": daily, "offServer": offServer})
}

func (s *Server) scheduleAppBackups(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	var in struct {
		Daily bool `json:"daily"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE apps SET backup_daily=$2 WHERE id=$1`, app.ID, in.Daily); err != nil {
		return err
	}
	return reply(w, 200, struct{}{})
}

func (s *Server) createServiceBackup(w http.ResponseWriter, r *http.Request) error {
	app, err := s.app(r)
	if err != nil {
		return err
	}
	targets, err := s.serviceTargets(r.Context(), app.ID, app.Name)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(targets, func(t deploy.Target) bool { return t.Service == r.PathValue("service") })
	if i < 0 {
		return notFound
	}
	return s.makeBackup(w, r, app.ID, targets[i])
}

type storedBackup struct {
	target       deploy.Target
	appID        int64
	file, remote string
}

// backup resolves the backup named in the path to what it belongs to.
func (s *Server) backup(r *http.Request) (storedBackup, error) {
	var b storedBackup
	id, err := pathID(r)
	if err != nil {
		return b, err
	}
	var databaseID int64
	var service string
	err = s.DB.QueryRow(r.Context(), `SELECT COALESCE(database_id, 0), COALESCE(app_id, 0), service, file, remote
		FROM backups WHERE id=$1 AND error=''`, id).Scan(&databaseID, &b.appID, &service, &b.file, &b.remote)
	if err != nil {
		return b, err
	}
	if databaseID != 0 {
		d, _, err := s.database(r, databaseID)
		b.target = d.Target()
		return b, err
	}
	var name string
	if err := s.DB.QueryRow(r.Context(), `SELECT name FROM apps WHERE id=$1`, b.appID).Scan(&name); err != nil {
		return b, err
	}
	targets, err := s.serviceTargets(r.Context(), b.appID, name)
	if err != nil {
		return b, err
	}
	i := slices.IndexFunc(targets, func(t deploy.Target) bool { return t.Service == service })
	if i < 0 {
		return b, conflict("The service this backup came from is not part of the live release.")
	}
	b.target = targets[i]
	return b, nil
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backup(r)
	if err != nil {
		return err
	}
	if !b.target.Restorable() {
		return conflict("Redis backups can be downloaded, but not restored from here.")
	}
	path, err := s.Engine.Fetch(r.Context(), b.target, b.file, b.remote)
	if err == nil {
		resume := func() {}
		if b.appID != 0 {
			resume, err = s.Engine.Pause(r.Context(), b.appID)
		}
		if err == nil {
			err = s.Engine.Restore(r.Context(), b.target, path)
			resume()
		}
	}
	if err != nil {
		return apiError{http.StatusBadGateway, strings.ToUpper(err.Error()[:1]) + err.Error()[1:]}
	}
	s.Engine.Activity(b.appID, b.target.Name, "Database restored from a backup")
	return reply(w, 200, struct{}{})
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backup(r)
	if err != nil {
		return err
	}
	path, err := s.Engine.Fetch(r.Context(), b.target, b.file, b.remote)
	if err != nil {
		return apiError{http.StatusNotFound, strings.ToUpper(err.Error()[:1]) + err.Error()[1:]}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+url.PathEscape(strings.ReplaceAll(b.target.Folder, "/", "-")+"-"+b.file)+`"`)
	http.ServeFile(w, r, path)
	return nil
}

func (s *Server) getStorage(w http.ResponseWriter, r *http.Request) error {
	storage, ok := s.Engine.Storage(r.Context())
	// Neither key is sent back.
	return reply(w, 200, map[string]any{"configured": ok, "endpoint": storage.Endpoint, "region": storage.Region,
		"bucket": storage.Bucket, "prefix": storage.Prefix})
}

// putStorage saves the settings only after they have worked. Empty keys keep the stored ones.
func (s *Server) putStorage(w http.ResponseWriter, r *http.Request) error {
	var in deploy.Storage
	if err := decode(r, &in); err != nil {
		return err
	}
	for _, field := range []*string{&in.Endpoint, &in.Region, &in.Bucket, &in.AccessKey, &in.SecretKey, &in.Prefix} {
		*field = strings.TrimSpace(*field)
	}
	if current, ok := s.Engine.Storage(r.Context()); ok && in.AccessKey == "" && in.SecretKey == "" {
		// Stored keys are only ever sent to the endpoint they were entered for.
		if in.Endpoint != current.Endpoint {
			return bad("Enter the keys again for a different endpoint.")
		}
		in.AccessKey, in.SecretKey = current.AccessKey, current.SecretKey
	}
	if in.Bucket == "" || in.AccessKey == "" || in.SecretKey == "" {
		return bad("Enter the bucket and both keys.")
	}
	if err := in.Check(r.Context()); err != nil {
		return bad("Could not write to the bucket: " + err.Error())
	}
	sealed, err := s.seal(in)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(r.Context(), `INSERT INTO settings VALUES ('storage', $1) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, sealed)
	if err != nil {
		return err
	}
	s.Engine.Activity(0, "", "Off-server backup storage connected")
	return reply(w, 200, struct{}{})
}

func (s *Server) deleteStorage(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM settings WHERE key='storage'`); err != nil {
		return err
	}
	s.Engine.Activity(0, "", "Off-server backup storage disconnected")
	return reply(w, 200, struct{}{})
}
