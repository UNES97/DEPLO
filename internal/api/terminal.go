package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"

	"github.com/UNES97/DEPLO/internal/deploy"
	"github.com/UNES97/DEPLO/internal/secret"
)

// terminalIdle closes a forgotten terminal.
const terminalIdle = 30 * time.Minute

func (s *Server) appTerminal(w http.ResponseWriter, r *http.Request) error {
	return s.terminal(w, r, func(ctx context.Context) (int64, string, string, error) {
		app, err := s.app(r)
		if err != nil {
			return 0, "", "", err
		}
		var container string
		err = s.DB.QueryRow(ctx, `SELECT d.container FROM apps a JOIN deployments d ON d.id=a.current_deployment_id WHERE a.id=$1`,
			app.ID).Scan(&container)
		if err != nil {
			return 0, "", "", conflict("This application has no live deployment yet.")
		}
		if service := r.URL.Query().Get("service"); service != "" {
			members, err := s.Engine.Members(ctx, app.ID)
			if err != nil {
				return 0, "", "", err
			}
			i := slices.IndexFunc(members, func(m deploy.Member) bool { return m.Name == service })
			if i < 0 {
				return 0, "", "", notFound
			}
			container = members[i].Container
		}
		return app.ID, app.Name, container, nil
	})
}

func (s *Server) databaseTerminal(w http.ResponseWriter, r *http.Request) error {
	return s.terminal(w, r, func(context.Context) (int64, string, string, error) {
		d, _, err := s.pathDatabase(r)
		if err != nil {
			return 0, "", "", err
		}
		return 0, d.Name, d.Container(), nil
	})
}

// terminal connects a websocket to a shell. Browsers cannot send an Authorization header with a
// websocket, so the session token arrives in the first message, and nothing happens before it is checked.
//
// Afterwards binary messages are keystrokes and text messages are window sizes.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request,
	target func(context.Context) (appID int64, name, container string, err error)) error {
	// Accept refuses pages from other origins.
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil
	}
	defer ws.CloseNow()
	// Room for pasting a large script.
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	refuse := func(reason string) error {
		_ = ws.Close(websocket.StatusPolicyViolation, reason[:min(len(reason), 120)])
		return nil
	}

	var hello struct {
		Token      string `json:"token"`
		Cols, Rows int
	}
	first, stop := context.WithTimeout(ctx, 10*time.Second)
	_, data, err := ws.Read(first)
	stop()
	if err != nil || json.Unmarshal(data, &hello) != nil {
		return refuse("Sign in to continue.")
	}
	var signedIn bool
	err = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE token_hash=$1 AND expires_at>now())`,
		secret.Hash(hello.Token)).Scan(&signedIn)
	if err != nil || !signedIn {
		return refuse("Sign in to continue.")
	}
	appID, name, container, err := target(ctx)
	if err != nil {
		return refuse(err.Error())
	}
	shell, err := deploy.OpenShell(ctx, container, hello.Cols, hello.Rows)
	if err != nil {
		return refuse("Could not open a shell: " + err.Error())
	}
	defer shell.Close()
	s.Engine.Activity(appID, name, "Terminal opened")

	go func() {
		buffer := make([]byte, 8192)
		for {
			n, err := shell.Read(buffer)
			if n > 0 && ws.Write(ctx, websocket.MessageBinary, buffer[:n]) != nil {
				break
			}
			if err != nil {
				_ = ws.Close(websocket.StatusNormalClosure, "The shell ended.")
				break
			}
		}
		cancel()
	}()

	idle := time.AfterFunc(terminalIdle, func() { _ = ws.Close(websocket.StatusNormalClosure, "Closed after 30 minutes without input.") })
	defer idle.Stop()
	for {
		kind, data, err := ws.Read(ctx)
		if err != nil {
			return nil
		}
		idle.Reset(terminalIdle)
		if kind == websocket.MessageBinary {
			if _, err := shell.Write(data); err != nil {
				return nil
			}
			continue
		}
		var size struct{ Cols, Rows int }
		if json.Unmarshal(data, &size) == nil {
			shell.Resize(ctx, size.Cols, size.Rows)
		}
	}
}
