package deploy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/UNES97/DEPLO/internal/db"
	"github.com/UNES97/DEPLO/internal/secret"
)

// The engine drives git and Docker through their CLIs. In tests, copies of this test binary
// stand in for both: they record each call and behave according to environment variables.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if os.Getenv("FAKE_LOG") != "" && (name == "git" || name == "docker") {
		fakeCommand(name, os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func fakeCommand(name string, args []string) {
	log, err := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(1)
	}
	fmt.Fprintln(log, name, strings.Join(args, " "))
	log.Close()

	switch {
	case name == "git" && args[0] == "clone":
		dir := args[len(args)-1]
		os.MkdirAll(dir, 0o700)
		switch os.Getenv("FAKE_REPO") {
		case "node":
			os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"start":"node server.js","build":"tsc"}}`), 0o600)
		case "compose":
			os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600)
			os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  web:\n    build: .\n    depends_on: [db]\n  db:\n    image: postgres:17\n"), 0o600)
		default:
			os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600)
		}
	case name == "git":
		fmt.Println("0123456789abcdef\nA commit")
	case args[0] == "build" && os.Getenv("FAKE_SLOW_BUILD") != "":
		time.Sleep(time.Minute)
	case args[0] == "port":
		fmt.Println(os.Getenv("FAKE_ADDR"))
	case args[0] == "inspect":
		if format := strings.Join(args, " "); strings.Contains(format, "RestartCount") {
			fmt.Println("true 0")
		} else if strings.Contains(format, "State.Running") {
			fmt.Println("true")
		}
	case args[0] == "ps":
		// Every container started and not yet removed.
		data, _ := os.ReadFile(os.Getenv("FAKE_LOG"))
		var up []string
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) > 4 && f[1] == "run" {
				up = append(up, f[4])
			} else if len(f) > 3 && f[1] == "create" {
				up = append(up, f[3])
			} else if len(f) > 2 && f[1] == "rm" {
				up = slices.DeleteFunc(up, func(n string) bool { return n == f[len(f)-1] })
			}
		}
		fmt.Println(strings.Join(up, "\n"))
	}
}

type harness struct {
	t     *testing.T
	e     *Engine
	ctx   context.Context
	appID int64
	log   string
}

func newHarness(t *testing.T) *harness {
	base := os.Getenv("DEPLO_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set DEPLO_TEST_DATABASE_URL to run the engine tests")
	}
	ctx := context.Background()

	// Each test gets its own schema, so existing tables are never touched.
	admin, err := db.Open(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + secret.Token()[:12]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})

	bin := t.TempDir()
	installFakes(t, bin)
	log := filepath.Join(t.TempDir(), "commands.log")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_LOG", log)
	t.Setenv("FAKE_SLOW_BUILD", "")
	t.Setenv("FAKE_REPO", "")

	box, err := secret.NewBox(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, e: NewEngine(pool, box, ""), ctx: ctx, log: log}
	h.healthy(true)
	err = pool.QueryRow(ctx, `INSERT INTO apps (name, slug, repo_url, port, health_timeout)
		VALUES ('Web', 'web', 'https://example.test/web', 3000, 5) RETURNING id`).Scan(&h.appID)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func installFakes(t *testing.T, dir string) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"git", "docker"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		src, err := os.Open(self)
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY, 0o700)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(dst, src)
		src.Close()
		if closeErr := dst.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
}

// healthy controls how containers started from now on answer the health check.
func (h *harness) healthy(ok bool) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	h.t.Cleanup(server.Close)
	h.t.Setenv("FAKE_ADDR", server.Listener.Addr().String())
}

func (h *harness) exec(sql string, args ...any) {
	if _, err := h.e.DB.Exec(h.ctx, sql, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) value(sql string, args ...any) (v string) {
	if err := h.e.DB.QueryRow(h.ctx, sql, args...).Scan(&v); err != nil {
		h.t.Fatal(err)
	}
	return v
}

func (h *harness) queue() (id int64) {
	if err := h.e.DB.QueryRow(h.ctx, `INSERT INTO deployments (app_id) VALUES ($1) RETURNING id`, h.appID).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *harness) deploy() int64 {
	id := h.queue()
	h.e.next(h.ctx)
	return id
}

func (h *harness) status(id int64) string {
	return h.value(`SELECT status FROM deployments WHERE id=$1`, id)
}

func (h *harness) live() string {
	return h.value(`SELECT COALESCE(current_deployment_id, 0)::text FROM apps WHERE id=$1`, h.appID)
}

func (h *harness) ran(command string) bool {
	data, _ := os.ReadFile(h.log)
	return slices.Contains(strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n"), command)
}

func TestFailedReleaseKeepsLiveVersion(t *testing.T) {
	h := newHarness(t)
	first := h.deploy()
	if h.status(first) != "healthy" || h.live() != fmt.Sprint(first) {
		t.Fatalf("first deployment: %s, live %s", h.status(first), h.live())
	}

	h.healthy(false)
	second := h.deploy()
	if h.status(second) != "failed" || h.live() != fmt.Sprint(first) {
		t.Fatalf("second deployment: %s, live %s", h.status(second), h.live())
	}
	if !h.ran(fmt.Sprintf("docker rm -f deplo-web-%d", second)) || h.ran(fmt.Sprintf("docker rm -f deplo-web-%d", first)) {
		t.Error("only the failed container should be removed")
	}
	if !h.ran(fmt.Sprintf("docker rmi deplo/web:%d", second)) || h.ran(fmt.Sprintf("docker rmi deplo/web:%d", first)) {
		t.Error("only the failed image should be removed")
	}
}

func TestCancelDuringBuild(t *testing.T) {
	h := newHarness(t)
	t.Setenv("FAKE_SLOW_BUILD", "1")
	id := h.queue()
	done := make(chan struct{})
	go func() {
		h.e.next(h.ctx)
		close(done)
	}()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		data, _ := os.ReadFile(h.log)
		if strings.Contains(string(data), "docker build") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("build did not start")
		}
	}
	if ok, err := h.e.Cancel(h.ctx, id); !ok || err != nil {
		t.Fatal("cancel refused", err)
	}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("cancelled build kept running")
	}
	if h.status(id) != "cancelled" || h.live() != "0" {
		t.Fatalf("status %s, live %s", h.status(id), h.live())
	}
}

func TestRollbackReusesImage(t *testing.T) {
	h := newHarness(t)
	first := h.deploy()
	h.deploy()
	if err := os.Truncate(h.log, 0); err != nil {
		t.Fatal(err)
	}
	var id int64
	err := h.e.DB.QueryRow(h.ctx, `INSERT INTO deployments (app_id, trigger, image, port)
		SELECT app_id, 'rollback', image, port FROM deployments WHERE id=$1 RETURNING id`, first).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	h.e.next(h.ctx)
	data, _ := os.ReadFile(h.log)
	if h.status(id) != "healthy" || h.live() != fmt.Sprint(id) || strings.Contains(string(data), "git clone") || strings.Contains(string(data), "docker build") {
		t.Fatalf("status %s, commands:\n%s", h.status(id), data)
	}
}

func TestRecoverAfterRestart(t *testing.T) {
	h := newHarness(t)
	live := h.deploy()
	var id int64
	err := h.e.DB.QueryRow(h.ctx, `INSERT INTO deployments (app_id, status, container)
		VALUES ($1, 'deploying', 'deplo-web-interrupted') RETURNING id`, h.appID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.e.Recover(h.ctx); err != nil {
		t.Fatal(err)
	}
	if h.status(id) != "failed" || h.live() != fmt.Sprint(live) || !h.ran("docker rm -f deplo-web-interrupted") {
		t.Fatalf("status %s, live %s", h.status(id), h.live())
	}
}

func TestOldImagesArePruned(t *testing.T) {
	h := newHarness(t)
	var ids []int64
	for range keepImages + 2 {
		ids = append(ids, h.deploy())
	}
	for i, id := range ids {
		old := i < 2
		if got := h.ran(fmt.Sprintf("docker rmi deplo/web:%d", id)); got != old {
			t.Errorf("image %d of %d removed=%v", i+1, len(ids), got)
		}
		if got := h.value(`SELECT image_removed::text FROM deployments WHERE id=$1`, id); got != fmt.Sprint(old) {
			t.Errorf("deployment %d image_removed=%s", id, got)
		}
	}
}

func TestStorageIsMountedUnderStableNames(t *testing.T) {
	h := newHarness(t)
	h.exec(`UPDATE apps SET volumes='{/data}'`)
	h.deploy()
	h.deploy()
	data, _ := os.ReadFile(h.log)
	mount := "-v " + volumeName("web", "/data") + ":/data"
	if strings.Count(string(data), mount) != 2 {
		t.Fatalf("both versions should mount the same storage:\n%s", data)
	}
}

func TestRepositoryWithoutDockerfileIsDetected(t *testing.T) {
	h := newHarness(t)
	t.Setenv("FAKE_REPO", "node")
	id := h.deploy()
	log := h.value(`SELECT string_agg(line, E'\n') FROM logs WHERE deployment_id=$1`, id)
	if h.status(id) != "healthy" || !strings.Contains(log, "Node.js") || !strings.Contains(log, "RUN npm run build") {
		t.Fatalf("status %s:\n%s", h.status(id), log)
	}
}

func TestImageApplicationIsPulledNotBuilt(t *testing.T) {
	h := newHarness(t)
	h.exec(`UPDATE apps SET image='nginx:alpine'`)
	id := h.deploy()
	data, _ := os.ReadFile(h.log)
	if h.status(id) != "healthy" || !h.ran("docker pull nginx:alpine") || strings.Contains(string(data), "git clone") {
		t.Fatalf("status %s:\n%s", h.status(id), data)
	}
}

func TestAnotherInstallationIsLeftAlone(t *testing.T) {
	h := newHarness(t)
	// Containers with look-alike names that this installation never recorded.
	f, err := os.OpenFile(h.log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(f, "docker run -d --name deplo-web-999")
	f.Close()
	h.e.Instance = "abc123"
	h.deploy()
	second := h.deploy()
	if h.ran("docker rm -f deplo-web-999") {
		t.Fatal("removed a container it did not create")
	}
	if got := h.value(`SELECT container || ' ' || image FROM deployments WHERE id=$1`, second); got != fmt.Sprintf("deplo-web-%d-abc123 deplo/web:%d-abc123", second, second) {
		t.Fatalf("names should carry the installation id: %s", got)
	}
	if err := h.e.RemoveApp(h.ctx, h.appID, "web"); err != nil {
		t.Fatal(err)
	}
	if h.ran("docker rm -f deplo-web-999") {
		t.Fatal("deleting removed a container it did not create")
	}
}

func TestComposeReleaseKeepsBackingServices(t *testing.T) {
	h := newHarness(t)
	t.Setenv("FAKE_REPO", "compose")
	h.exec(`UPDATE apps SET compose_file='compose.yaml', compose_service='web'`)
	first := h.deploy()
	second := h.deploy()
	database := fmt.Sprintf("deplo-web-%d-db", first)
	if h.status(second) != "healthy" || h.live() != fmt.Sprint(second) {
		t.Fatalf("second release: %s", h.status(second))
	}
	members, err := h.e.Members(h.ctx, h.appID)
	if err != nil || len(members) != 2 || members[0].Container != database || members[1].Container != fmt.Sprintf("deplo-web-%d", second) {
		t.Fatalf("members %+v %v", members, err)
	}
	if !h.ran(fmt.Sprintf("docker rm -f deplo-web-%d", first)) || h.ran("docker rm -f "+database) {
		t.Fatal("only the old web container should be removed")
	}

	h.healthy(false)
	third := h.deploy()
	if h.status(third) != "failed" || h.live() != fmt.Sprint(second) {
		t.Fatalf("third release: %s, live %s", h.status(third), h.live())
	}
	if !h.ran(fmt.Sprintf("docker rm -f deplo-web-%d", third)) || h.ran("docker rm -f "+database) || h.ran(fmt.Sprintf("docker rm -f deplo-web-%d", second)) {
		t.Fatal("a failed release should remove only what it added")
	}
}

func TestFailedBackupsDoNotPushOutGoodOnes(t *testing.T) {
	h := newHarness(t)
	h.e.BackupDir = t.TempDir()
	var id int64
	err := h.e.DB.QueryRow(h.ctx, `INSERT INTO databases (name, slug, engine, password) VALUES ('d', 'd', 'postgres', '') RETURNING id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	h.exec(`INSERT INTO backups (database_id, file) VALUES ($1, 'good')`, id)
	for range keepBackups + 2 {
		h.exec(`INSERT INTO backups (database_id, file, error) VALUES ($1, 'bad', 'boom')`, id)
	}
	h.e.pruneBackups(h.ctx, Database{ID: id, Slug: "d", Engine: "postgres"}.Target())
	got := h.value(`SELECT count(*) FILTER (WHERE error='') || ' ' || count(*) FILTER (WHERE error<>'') FROM backups`)
	if got != fmt.Sprintf("1 %d", keepBackups) {
		t.Fatalf("good and failed kept: %s", got)
	}
}

func TestAppLimitsAreApplied(t *testing.T) {
	h := newHarness(t)
	h.exec(`UPDATE apps SET memory_mb=1024`)
	h.deploy()
	data, _ := os.ReadFile(h.log)
	if !strings.Contains(string(data), "--memory 1024m") {
		t.Fatalf("memory limit not passed to Docker:\n%s", data)
	}
}
