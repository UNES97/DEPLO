package deploy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Shell is an interactive shell inside a container. Reading and writing go to its terminal.
//
// It talks to the Docker Engine API directly, because the docker command line only allocates a
// terminal when it is itself attached to one.
type Shell struct {
	conn net.Conn
	out  *bufio.Reader
	id   string
}

func dockerSocket() (string, error) {
	host := os.Getenv("DOCKER_HOST")
	if host == "" {
		return "/var/run/docker.sock", nil
	}
	if path, ok := strings.CutPrefix(host, "unix://"); ok {
		return path, nil
	}
	return "", errors.New("the terminal needs Docker's unix socket")
}

func dialDocker(ctx context.Context) (net.Conn, error) {
	path, err := dockerSocket()
	if err != nil {
		return nil, err
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", path)
}

func dockerAPI(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return dialDocker(ctx) },
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var problem struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&problem)
		return fmt.Errorf("docker: %s", problem.Message)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// OpenShell starts bash, or sh where there is no bash, in a running container.
func OpenShell(ctx context.Context, container string, cols, rows int) (*Shell, error) {
	var created struct{ Id string }
	err := dockerAPI(ctx, "/containers/"+url.PathEscape(container)+"/exec", map[string]any{
		"AttachStdin": true, "AttachStdout": true, "AttachStderr": true, "Tty": true,
		"Env": []string{"TERM=xterm-256color"},
		"Cmd": []string{"/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"},
	}, &created)
	if err != nil {
		return nil, err
	}

	// Starting the command turns the connection into its input and output.
	conn, err := dialDocker(ctx)
	if err != nil {
		return nil, err
	}
	const body = `{"Detach":false,"Tty":true}`
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	_, err = fmt.Fprintf(conn, "POST /exec/%s/start HTTP/1.1\r\nHost: docker\r\nContent-Type: application/json\r\n"+
		"Connection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: %d\r\n\r\n%s", created.Id, len(body), body)
	var res *http.Response
	out := bufio.NewReader(conn)
	if err == nil {
		res, err = http.ReadResponse(out, nil)
	}
	if err == nil && res.StatusCode != http.StatusSwitchingProtocols && res.StatusCode != http.StatusOK {
		err = fmt.Errorf("docker answered HTTP %d", res.StatusCode)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	s := &Shell{conn: conn, out: out, id: created.Id}
	s.Resize(ctx, cols, rows)
	return s, nil
}

func (s *Shell) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *Shell) Write(p []byte) (int, error) { return s.conn.Write(p) }

// Resize tells programs such as editors how big the window is. Sizes outside reason are ignored.
func (s *Shell) Resize(ctx context.Context, cols, rows int) {
	if cols < 2 || cols > 1000 || rows < 2 || rows > 1000 {
		return
	}
	_ = dockerAPI(ctx, fmt.Sprintf("/exec/%s/resize?h=%d&w=%d", s.id, rows, cols), struct{}{}, nil)
}

// Close asks the shell to exit before disconnecting: Docker would otherwise leave it running.
func (s *Shell) Close() error {
	_ = s.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	// Interrupt what is running, clear the line, then leave.
	_, _ = s.conn.Write([]byte("\x03"))
	time.Sleep(100 * time.Millisecond)
	_, _ = s.conn.Write([]byte("\x15exit\r"))
	time.Sleep(200 * time.Millisecond)
	return s.conn.Close()
}
