package api

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/UNES97/DEPLO/internal/deploy"
	"github.com/UNES97/DEPLO/internal/secret"
)

type databaseView struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Engine    string    `json:"engine"`
	State     string    `json:"state"`
	Daily     bool      `json:"daily"`
	CreatedAt time.Time `json:"createdAt"`
	URL       string    `json:"url,omitempty"`
}

type backupView struct {
	ID        int64     `json:"id"`
	Size      int64     `json:"size"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Server) database(r *http.Request, id int64) (deploy.Database, databaseView, error) {
	var d deploy.Database
	var v databaseView
	var sealed string
	err := s.DB.QueryRow(r.Context(), `SELECT id, name, slug, engine, password, daily, created_at FROM databases WHERE id=$1`, id).
		Scan(&d.ID, &d.Name, &d.Slug, &d.Engine, &sealed, &v.Daily, &v.CreatedAt)
	if err != nil {
		return d, v, err
	}
	if d.Password, err = s.Engine.Box.Open(sealed); err != nil {
		return d, v, conflict("The database password cannot be decrypted. The secret key has changed.")
	}
	v.ID, v.Name, v.Engine = d.ID, d.Name, d.Engine
	return d, v, nil
}

func (s *Server) pathDatabase(r *http.Request) (deploy.Database, databaseView, error) {
	id, err := pathID(r)
	if err != nil {
		return deploy.Database{}, databaseView{}, err
	}
	return s.database(r, id)
}

func (s *Server) listDatabases(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.DB.Query(r.Context(), `SELECT id, name, engine, slug, daily, created_at FROM databases ORDER BY name`)
	if err != nil {
		return err
	}
	list := []databaseView{}
	var targets []deploy.Database
	for rows.Next() {
		var v databaseView
		var d deploy.Database
		if err := rows.Scan(&v.ID, &v.Name, &v.Engine, &d.Slug, &v.Daily, &v.CreatedAt); err != nil {
			return err
		}
		d.Engine = v.Engine
		list, targets = append(list, v), append(targets, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	states := s.Engine.DatabaseStates(r.Context(), targets)
	for i := range list {
		list[i].State = states[targets[i].Container()]
	}
	return reply(w, 200, list)
}

func (s *Server) createDatabase(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name   string `json:"name"`
		Engine string `json:"engine"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if deploy.Slug(in.Name) == "" || len(in.Name) > 40 {
		return bad("Name must be 1 to 40 characters and contain a letter or number.")
	}
	if !deploy.ValidEngine(in.Engine) {
		return bad("Choose PostgreSQL, MySQL or Redis.")
	}
	d := deploy.Database{Name: in.Name, Slug: deploy.Slug(in.Name) + s.Engine.Suffix(), Engine: in.Engine, Password: secret.Token()}
	err := s.DB.QueryRow(r.Context(), `INSERT INTO databases (name, slug, engine, password) VALUES ($1,$2,$3,$4) RETURNING id`,
		d.Name, d.Slug, d.Engine, s.Engine.Box.Seal(d.Password)).Scan(&d.ID)
	if uniqueViolation(err, "databases_slug_key") {
		return conflict("A database with a similar name already exists.")
	} else if err != nil {
		return err
	}
	if err := s.Engine.CreateDatabase(r.Context(), d); err != nil {
		_, _ = s.DB.Exec(r.Context(), `DELETE FROM databases WHERE id=$1`, d.ID)
		return apiError{http.StatusBadGateway, strings.ToUpper(err.Error()[:1]) + err.Error()[1:]}
	}
	s.Engine.Activity(0, d.Name, "Database created")
	return reply(w, 201, map[string]int64{"id": d.ID})
}

func (s *Server) getDatabase(w http.ResponseWriter, r *http.Request) error {
	d, v, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	v.URL, v.State = d.URL(), s.Engine.DatabaseStates(r.Context(), []deploy.Database{d})[d.Container()]
	rows, err := s.DB.Query(r.Context(), `SELECT id, size, error, created_at FROM backups WHERE database_id=$1 ORDER BY id DESC`, d.ID)
	if err != nil {
		return err
	}
	backups, err := pgx.CollectRows(rows, pgx.RowToStructByPos[backupView])
	if err != nil {
		return err
	}
	return reply(w, 200, map[string]any{"database": v, "backups": backups, "restorable": deploy.Restorable(d.Engine)})
}

func (s *Server) updateDatabase(w http.ResponseWriter, r *http.Request) error {
	d, _, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	var in struct {
		Daily bool `json:"daily"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE databases SET daily=$2 WHERE id=$1`, d.ID, in.Daily); err != nil {
		return err
	}
	return reply(w, 200, struct{}{})
}

func (s *Server) deleteDatabase(w http.ResponseWriter, r *http.Request) error {
	d, _, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	if err := s.Engine.RemoveDatabase(r.Context(), d); err != nil {
		return apiError{http.StatusBadGateway, "Docker could not remove the database: " + err.Error()}
	}
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM databases WHERE id=$1`, d.ID); err != nil {
		return err
	}
	s.Engine.Activity(0, d.Name, "Database deleted")
	return reply(w, 200, struct{}{})
}

// attachDatabase puts the connection string into an application's environment.
func (s *Server) attachDatabase(w http.ResponseWriter, r *http.Request) error {
	d, _, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	var in struct {
		AppID    int64  `json:"appId"`
		Variable string `json:"variable"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	env, err := s.env(r.Context(), in.AppID)
	if err != nil {
		return err
	}
	env[strings.TrimSpace(in.Variable)] = d.URL()
	if err := s.saveEnv(r.Context(), in.AppID, env); err != nil {
		return err
	}
	var name string
	if err := s.DB.QueryRow(r.Context(), `SELECT name FROM apps WHERE id=$1`, in.AppID).Scan(&name); err != nil {
		return err
	}
	s.Engine.Activity(in.AppID, name, "Environment variables updated: connected to "+d.Name)
	return reply(w, 200, struct{}{})
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) error {
	d, _, err := s.pathDatabase(r)
	if err != nil {
		return err
	}
	if err := s.Engine.Backup(r.Context(), d); err != nil {
		return apiError{http.StatusBadGateway, "The backup failed. Check that the database is ready."}
	}
	s.Engine.Activity(0, d.Name, "Database backed up")
	return reply(w, 201, struct{}{})
}

func (s *Server) backup(r *http.Request) (deploy.Database, string, time.Time, error) {
	var databaseID int64
	var file string
	var at time.Time
	id, err := pathID(r)
	if err != nil {
		return deploy.Database{}, "", at, err
	}
	err = s.DB.QueryRow(r.Context(), `SELECT database_id, file, created_at FROM backups WHERE id=$1 AND error=''`, id).
		Scan(&databaseID, &file, &at)
	if err != nil {
		return deploy.Database{}, "", at, err
	}
	d, _, err := s.database(r, databaseID)
	return d, file, at, err
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) error {
	d, file, _, err := s.backup(r)
	if err != nil {
		return err
	}
	if !deploy.Restorable(d.Engine) {
		return conflict("Redis backups can be downloaded, but not restored from here.")
	}
	if err := s.Engine.Restore(r.Context(), d, file); err != nil {
		return apiError{http.StatusBadGateway, strings.ToUpper(err.Error()[:1]) + err.Error()[1:]}
	}
	s.Engine.Activity(0, d.Name, "Database restored from a backup")
	return reply(w, 200, struct{}{})
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) error {
	d, file, _, err := s.backup(r)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+url.PathEscape(d.Slug+"-"+file)+`"`)
	http.ServeFile(w, r, s.Engine.BackupPath(d, file))
	return nil
}

func (s *Server) getNotifications(w http.ResponseWriter, r *http.Request) error {
	n, ok := s.Engine.Notification(r.Context())
	host := ""
	if u, err := url.Parse(n.URL); ok && err == nil {
		host = u.Hostname()
	}
	return reply(w, 200, map[string]any{"host": host, "successes": n.Successes})
}

// putNotifications saves the destination. An empty URL keeps the one already stored.
func (s *Server) putNotifications(w http.ResponseWriter, r *http.Request) error {
	var in deploy.Notify
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.URL = strings.TrimSpace(in.URL); in.URL == "" {
		current, ok := s.Engine.Notification(r.Context())
		if !ok {
			return bad("Enter a webhook URL or an smtp:// address.")
		}
		in.URL = current.URL
	} else if err := deploy.ValidateNotifyURL(in.URL); err != nil {
		return bad(err.Error())
	}
	sealed, err := s.seal(in)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(r.Context(), `INSERT INTO settings VALUES ('notify', $1) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, sealed)
	if err != nil {
		return err
	}
	return reply(w, 200, struct{}{})
}

func (s *Server) deleteNotifications(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM settings WHERE key='notify'`); err != nil {
		return err
	}
	return reply(w, 200, struct{}{})
}

func (s *Server) testNotifications(w http.ResponseWriter, r *http.Request) error {
	n, ok := s.Engine.Notification(r.Context())
	if !ok {
		return conflict("Save a destination first.")
	}
	if err := deploy.Send(r.Context(), n.URL, "DEPLO test message\nNotifications are working."); err != nil {
		return apiError{http.StatusBadGateway, "The test message was not delivered: " + err.Error()}
	}
	return reply(w, 200, struct{}{})
}
