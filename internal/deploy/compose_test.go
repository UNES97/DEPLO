package deploy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sample = `
services:
  proxy:
    image: nginx:alpine
    ports: ["80:80"]
    volumes: ["./nginx.conf:/etc/nginx/conf.d/default.conf:ro"]
    depends_on: [api]
  api:
    build: ./api
    command: node server.js --name "my app"
    environment:
      DB_PASSWORD: ${DB_PASSWORD:-secret}
      TOKEN: ${API_TOKEN}
    volumes: ["./api:/app", "uploads:/app/uploads"]
    depends_on:
      db: {condition: service_healthy}
  db:
    image: postgres:17
    ports: ["5432:5432"]
    volumes: ["data:/var/lib/postgresql/data"]
    healthcheck: {test: ["CMD", "pg_isready", "-U", "x"]}
volumes: {data: {}, uploads: {}}
`

func TestReadStack(t *testing.T) {
	dir := repository(t, map[string]string{"docker-compose.yml": sample, "api/Dockerfile": "FROM x", "nginx.conf": "server {}"})
	stack, missing, err := ReadStack(dir, "docker-compose.yml", map[string]string{"DB_PASSWORD": "chosen"})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range stack.Services {
		order = append(order, s.Name)
	}
	db, api, proxy := stack.Services[0], stack.Services[1], stack.Services[2]
	if strings.Join(order, ",") != "db,api,proxy" || !slices.Equal(missing, []string{"API_TOKEN"}) {
		t.Fatalf("order %v, missing %v", order, missing)
	}
	if api.Env["DB_PASSWORD"] != "chosen" || !slices.Equal(api.Command, []string{"node", "server.js", "--name", "my app"}) {
		t.Errorf("api: %+v", api)
	}
	if len(api.Mounts) != 1 || api.Mounts[0].Volume != "uploads" || len(api.Files) != 1 || api.Files[0].Target != "/app" || !slices.Equal(api.WaitHealthy, []string{"db"}) {
		t.Errorf("the source mount should be copied in: %+v %+v", api.Mounts, api.Files)
	}
	if len(proxy.Files) != 1 || proxy.Files[0].Target != "/etc/nginx/conf.d/default.conf" || db.Health.Command != "'pg_isready' '-U' 'x'" {
		t.Errorf("proxy %+v db %+v", proxy.Files, db.Health)
	}
	if name, port := stack.WebService(); name != "proxy" || port != 80 {
		t.Errorf("web service %s:%d", name, port)
	}
}

func TestReadStackRefusesHostAccess(t *testing.T) {
	t.Setenv("DEPLO_SECRET_KEY", "must-not-leak")
	for name, body := range map[string]string{
		"privileged":     "image: a\n    privileged: true",
		"docker socket":  "image: a\n    volumes: ['/var/run/docker.sock:/var/run/docker.sock']",
		"host folder":    "image: a\n    volumes: ['/etc:/host']",
		"climbing mount": "image: a\n    volumes: ['../../..:/host']",
		"long form bind": "image: a\n    volumes: [{type: bind, source: /, target: /host}]",
		"host network":   "image: a\n    network_mode: host",
		"extends":        "extends: {file: /etc/passwd, service: a}",
		"outside build":  "build: ../..",
		"remote build":   "build: https://example.test/x.git",
		"env file":       "image: a\n    env_file: /proc/self/environ",
		"option image":   "image: --privileged",
	} {
		dir := repository(t, map[string]string{"compose.yaml": "services:\n  x:\n    " + body + "\n"})
		if _, _, err := ReadStack(dir, "compose.yaml", nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	dir := repository(t, map[string]string{"compose.yaml": "services:\n  x:\n    image: a\n    environment: {LEAK: '${DEPLO_SECRET_KEY}'}\n"})
	stack, _, err := ReadStack(dir, "compose.yaml", nil)
	if err != nil || stack.Services[0].Env["LEAK"] != "" {
		t.Errorf("DEPLO's environment was read: %v %v", stack, err)
	}
}

func TestReadStackRefusesLinksOutOfTheRepository(t *testing.T) {
	outside := t.TempDir()
	dir := repository(t, map[string]string{"compose.yaml": "services:\n  x:\n    image: a\n    volumes: ['./link:/data']\n"})
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks are not available")
	}
	if _, _, err := ReadStack(dir, "compose.yaml", nil); err == nil {
		t.Fatal("a link out of the repository was accepted")
	}
}
