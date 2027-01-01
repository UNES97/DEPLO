// Package api serves the DEPLO HTTP API, web interface and application proxy.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/UNES97/DEPLO/internal/deploy"
	"github.com/UNES97/DEPLO/internal/secret"
)

type Server struct {
	DB         *pgxpool.Pool
	Engine     *deploy.Engine
	Web        fs.FS
	SetupToken string
	// AppURL is the public address pattern of applications, containing {slug}.
	AppURL     string
	BaseDomain string
	// PanelDomain serves DEPLO itself through the application proxy, when set.
	PanelDomain string
	PublicIP    string
	// HTTPS is true when DEPLO obtains certificates for application domains.
	HTTPS bool

	login sync.Mutex
	// measured keeps the last docker stats, so that open pages share one measurement.
	measured struct {
		sync.Mutex
		at      time.Time
		value   map[string]any
		history []sample
	}
}

type handler func(http.ResponseWriter, *http.Request) error

type apiError struct {
	status  int
	message string
}

func (e apiError) Error() string { return e.message }

func bad(message string) error {
	return apiError{http.StatusBadRequest, strings.ToUpper(message[:1]) + message[1:]}
}
func conflict(message string) error { return apiError{http.StatusConflict, message} }

var notFound = apiError{http.StatusNotFound, "Not found."}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	public := func(pattern string, h handler) { mux.Handle(pattern, wrap(h)) }
	private := func(pattern string, h handler) { mux.Handle(pattern, wrap(s.authed(h))) }

	public("GET /api/setup", s.setupState)
	public("POST /api/setup", s.setup)
	public("POST /api/login", s.signIn)
	private("POST /api/logout", s.signOut)
	private("GET /api/overview", s.overview)
	private("GET /api/resources", s.resources)
	private("GET /api/activity", s.activity)
	private("GET /api/apps", s.listApps)
	private("POST /api/apps", s.createApp)
	private("GET /api/apps/{id}", s.getApp)
	private("PUT /api/apps/{id}", s.updateApp)
	private("DELETE /api/apps/{id}", s.deleteApp)
	private("GET /api/apps/{id}/env", s.getEnv)
	private("PUT /api/apps/{id}/env", s.putEnv)
	private("POST /api/apps/{id}/deploy", s.startDeploy)
	private("POST /api/apps/{id}/restart", s.control("restart"))
	private("POST /api/apps/{id}/stop", s.control("stop"))
	private("POST /api/apps/{id}/start", s.control("start"))
	private("GET /api/apps/{id}/domain", s.domainStatus)
	private("GET /api/apps/{id}/webhook", s.webhook)
	public("POST /api/hooks/{id}", s.hook)
	private("POST /api/inspect", s.inspect)
	private("POST /api/databases/{id}/variables", s.databaseVariables)
	private("POST /api/deployments/{id}/fix", s.applyFix)
	private("GET /api/databases", s.listDatabases)
	private("POST /api/databases", s.createDatabase)
	private("GET /api/databases/{id}", s.getDatabase)
	private("PUT /api/databases/{id}", s.updateDatabase)
	private("DELETE /api/databases/{id}", s.deleteDatabase)
	private("POST /api/databases/{id}/attach", s.attachDatabase)
	private("POST /api/databases/{id}/backups", s.createBackup)
	private("POST /api/backups/{id}/restore", s.restoreBackup)
	private("GET /api/backups/{id}/download", s.downloadBackup)
	private("GET /api/apps/{id}/backups", s.appBackups)
	private("PUT /api/apps/{id}/backups", s.scheduleAppBackups)
	private("POST /api/apps/{id}/backups/{service}", s.createServiceBackup)
	private("GET /api/storage", s.getStorage)
	private("PUT /api/storage", s.putStorage)
	private("DELETE /api/storage", s.deleteStorage)
	public("GET /api/apps/{id}/terminal", s.appTerminal)
	public("GET /api/databases/{id}/terminal", s.databaseTerminal)
	private("GET /api/notifications", s.getNotifications)
	private("PUT /api/notifications", s.putNotifications)
	private("DELETE /api/notifications", s.deleteNotifications)
	private("POST /api/notifications/test", s.testNotifications)
	private("GET /api/apps/{id}/logs", s.runtimeLogs)
	private("GET /api/deployments/{id}", s.getDeployment)
	private("GET /api/deployments/{id}/logs", s.buildLogs)
	private("POST /api/deployments/{id}/cancel", s.cancel)
	private("POST /api/deployments/{id}/rollback", s.rollback)
	private("GET /api/github", s.githubStatus)
	private("PUT /api/github", s.githubConnect)
	private("DELETE /api/github", s.githubDisconnect)
	private("GET /api/github/repos", s.githubRepos)
	mux.Handle("/api/", wrap(func(http.ResponseWriter, *http.Request) error { return notFound }))
	mux.Handle("/", s.static())

	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// static serves the built interface, falling back to index.html for client-side routes.
func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(s.Web, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}

func wrap(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// GitHub payloads can be much larger than anything the interface sends.
		limit := int64(1 << 20)
		if strings.HasPrefix(r.URL.Path, "/api/hooks/") {
			limit = 10 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		err := h(w, r)
		if err == nil {
			return
		}
		var e apiError
		switch {
		case errors.As(err, &e):
		case errors.Is(err, pgx.ErrNoRows):
			e = notFound
		default:
			log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
			e = apiError{http.StatusInternalServerError, "Something went wrong. Check the DEPLO server log."}
		}
		reply(w, e.status, map[string]string{"error": e.message})
	})
}

func reply(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func (s *Server) seal(v any) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return s.Engine.Box.Seal(string(plain)), nil
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return bad("Invalid request body.")
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, notFound
	}
	return id, nil
}

// Sessions use bearer tokens, not cookies: deployed apps on the same host cannot receive them.
func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func (s *Server) authed(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		var ok bool
		err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM sessions WHERE token_hash=$1 AND expires_at>now())`,
			secret.Hash(bearer(r))).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return apiError{http.StatusUnauthorized, "Sign in to continue."}
		}
		return h(w, r)
	}
}

type credentials struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	SetupToken string `json:"setupToken"`
}

func (s *Server) hasAdmin(ctx context.Context) (ok bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin)`).Scan(&ok)
	return
}

func (s *Server) setupState(w http.ResponseWriter, r *http.Request) error {
	ok, err := s.hasAdmin(r.Context())
	if err != nil {
		return err
	}
	return reply(w, 200, map[string]bool{"needsSetup": !ok})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	var c credentials
	if err := decode(r, &c); err != nil {
		return err
	}
	if secret.Hash(strings.TrimSpace(c.SetupToken)) != secret.Hash(s.SetupToken) {
		return apiError{http.StatusForbidden, "The setup token is incorrect. Copy it from the DEPLO server log."}
	}
	if !strings.Contains(c.Email, "@") || len(c.Password) < 10 || len(c.Password) > 72 {
		return bad("Enter an email address and a password of 10 to 72 characters.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tag, err := s.DB.Exec(r.Context(), `INSERT INTO admin VALUES (1, $1, $2) ON CONFLICT DO NOTHING`, strings.TrimSpace(c.Email), string(hash))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflict("An account already exists. Sign in instead.")
	}
	return s.newSession(w, r)
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) error {
	var c credentials
	if err := decode(r, &c); err != nil {
		return err
	}
	// One attempt at a time, with a delay after failures, limits password guessing.
	s.login.Lock()
	defer s.login.Unlock()
	var email, hash string
	err := s.DB.QueryRow(r.Context(), `SELECT email, password_hash FROM admin`).Scan(&email, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !strings.EqualFold(email, strings.TrimSpace(c.Email)) || bcrypt.CompareHashAndPassword([]byte(hash), []byte(c.Password)) != nil {
		time.Sleep(time.Second)
		return apiError{http.StatusUnauthorized, "Email or password is incorrect."}
	}
	return s.newSession(w, r)
}

func (s *Server) newSession(w http.ResponseWriter, r *http.Request) error {
	token := secret.Token()
	_, err := s.DB.Exec(r.Context(), `WITH expired AS (DELETE FROM sessions WHERE expires_at<now())
		INSERT INTO sessions VALUES ($1, now() + interval '7 days')`, secret.Hash(token))
	if err != nil {
		return err
	}
	return reply(w, 200, map[string]string{"token": token})
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, secret.Hash(bearer(r))); err != nil {
		return err
	}
	return reply(w, 200, struct{}{})
}

// uniqueViolation reports whether err broke the named unique constraint.
func uniqueViolation(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == constraint
}
