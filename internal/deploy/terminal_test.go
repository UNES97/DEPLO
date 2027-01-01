package deploy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestServiceEngine(t *testing.T) {
	for image, want := range map[string]string{
		"postgres:15-alpine":                 "postgres",
		"postgis/postgis:16":                 "postgres",
		"docker.io/library/mariadb@sha256:x": "mysql",
		"valkey/valkey":                      "redis",
		"mongo":                              "mongo",
		"nginx:alpine":                       "",
		"prodrigestivill/postgres-backup":    "",
		"registry.test/mysql-exporter:1":     "",
	} {
		if got := ServiceEngine(Member{Image: image}); got != want {
			t.Errorf("%s: %q", image, got)
		}
	}
	if got := ServiceEngine(Member{Image: "postgres:17", Built: true}); got != "" {
		t.Errorf("a service built from the repository is not a known database: %q", got)
	}
}

func TestShellSpeaksToDockerOverItsSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a unix socket")
	}
	socket := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var paths []string
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.RequestURI())
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/exec"):
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"Id":"abc"}`)
		case strings.HasSuffix(r.URL.Path, "/start"):
			io.Copy(io.Discard, r.Body)
			conn, buffered, _ := http.NewResponseController(w).Hijack()
			defer conn.Close()
			// Output sent together with the headers must not be lost.
			io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n$ ")
			line, _ := bufio.NewReader(buffered).ReadString('\n')
			io.WriteString(conn, "got "+line)
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	t.Setenv("DOCKER_HOST", "unix://"+socket)

	shell, err := OpenShell(context.Background(), "web-1", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Close()
	io.WriteString(shell, "ls\n")
	out, err := io.ReadAll(shell)
	if err != nil || string(out) != "$ got ls\n" {
		t.Fatalf("%q %v", out, err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := "/containers/web-1/exec,/exec/abc/start,/exec/abc/resize?h=24&w=80"
	if got := strings.Join(paths, ","); got != want {
		t.Fatalf("calls: %s", got)
	}
}
