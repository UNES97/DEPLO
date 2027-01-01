package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repository(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAnalyze(t *testing.T) {
	for name, tc := range map[string]struct {
		files     map[string]string
		framework string
		port      int
		database  string
		contains  string
	}{
		"vite front end is built and served statically": {
			map[string]string{"package.json": `{"scripts":{"dev":"vite","build":"vite build"},"devDependencies":{"vite":"6"}}`, "index.html": "<div>"},
			"Vite static site", 80, "", "COPY --from=build /app/dist",
		},
		"node server with a fixed port": {
			map[string]string{"package.json": `{"dependencies":{"pg":"8"}}`, "server.js": "app.listen(4100)"},
			"Node.js", 4100, "postgres", `CMD node "server.js"`,
		},
		"fastapi": {
			map[string]string{"requirements.txt": "fastapi\nredis\n", "api/main.py": "app = FastAPI()"},
			"FastAPI", 8000, "redis", "uvicorn api.main:app",
		},
		"dockerfile exposes the port": {
			map[string]string{"Dockerfile": "FROM x\nEXPOSE 8765\n", "docker-compose.yml": "services:\n  db:\n    image: mysql:8\n"},
			"Dockerfile", 8765, "mysql", "",
		},
	} {
		p, err := Analyze(repository(t, tc.files), "Dockerfile", "")
		if err != nil || p.Framework != tc.framework || p.Port != tc.port || p.Database != tc.database || !strings.Contains(p.Generated, tc.contains) {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
}

func TestAnalyzeListsVariables(t *testing.T) {
	p, err := Analyze(repository(t, map[string]string{
		"package.json": `{"scripts":{"start":"node a.js"}}`,
		".env.example": "API_KEY=\n# comment\nPORT=1\n",
		"a.js":         "const a = process.env.API_KEY; const b = process.env.LOG_LEVEL || 'info'",
	}), "Dockerfile", "")
	if err != nil || len(p.Env) != 2 || p.Env[0] != (EnvHint{Name: "API_KEY"}) || !p.Env[1].Optional {
		t.Fatalf("%+v %v", p.Env, err)
	}
}

func TestAnalyzeSuggestsComposeFiles(t *testing.T) {
	p, err := Analyze(repository(t, map[string]string{
		"compose.yaml":   "services:\n  api:\n    build: ./api\n  db:\n    image: postgres:17\n    environment: {POSTGRES_PASSWORD: '${DB_PASSWORD:?set it}'}\n",
		"api/Dockerfile": "FROM x\nEXPOSE 8000\n",
	}), "Dockerfile", "")
	if err != nil || !p.Supported || p.Compose == nil || !p.Compose.Recommended {
		t.Fatalf("%+v %v", p, err)
	}
	if p.Compose.Service != "api" || p.Compose.Port != 8000 || len(p.Compose.Env) != 1 || p.Compose.Env[0].Name != "DB_PASSWORD" {
		t.Fatalf("%+v", p.Compose)
	}

	p, err = Analyze(repository(t, map[string]string{"compose.yaml": "services:\n  db:\n    image: postgres:17\n    ports: ['5432:5432']\n", "index.html": "x"}), "Dockerfile", "")
	if err != nil || p.Compose != nil || p.Framework != "Static site" {
		t.Fatalf("a development database is not an application: %+v %v", p, err)
	}
}

func TestAnalyzeDoesNotFollowLinksOutOfTheRepository(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("STOLEN_VALUE=abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := repository(t, map[string]string{"index.html": "x"})
	if err := os.Symlink(outside, filepath.Join(dir, ".env.example")); err != nil {
		t.Skip("symlinks are not available")
	}
	p, err := Analyze(dir, "Dockerfile", "")
	if err != nil || len(p.Env) != 0 {
		t.Fatalf("read through a link: %+v %v", p.Env, err)
	}
}

func TestDiagnose(t *testing.T) {
	for name, tc := range map[string]struct {
		symptoms   Symptoms
		fix, value string
	}{
		"wrong port":     {Symptoms{Listening: []Listener{{8000, false}}, Port: 3000}, "port", "8000"},
		"localhost only": {Symptoms{Listening: []Listener{{3000, true}}, Port: 3000}, "env", "0.0.0.0"},
		"missing value":  {Symptoms{Log: []string{"Error: DATABASE_URL is not set"}, Port: 3000}, "env", ""},
		"python key":     {Symptoms{Log: []string{"KeyError: 'SECRET_KEY'"}, Port: 3000}, "env", ""},
		"no database":    {Symptoms{Log: []string{"Error: connect ECONNREFUSED 127.0.0.1:3306"}, Port: 3000}, "database", "mysql"},
		"out of memory":  {Symptoms{OOM: true, MemoryMB: 512, Port: 3000}, "memory", "1024"},
		"slow to start":  {Symptoms{Running: true, Timeout: 60, Port: 7860}, "timeout", "180"},
	} {
		d := Diagnose(tc.symptoms)
		if d == nil || d.Fix != tc.fix || d.Value != tc.value {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if d := Diagnose(Symptoms{Log: []string{"all good"}, Listening: []Listener{{3000, false}}, Port: 3000}); d != nil {
		t.Errorf("invented a problem: %+v", d)
	}
}

func TestParseListeners(t *testing.T) {
	table := "  sl  local_address rem_address   st\n" +
		"   0: 00000000:1F40 00000000:0000 0A\n" +
		"   1: 0100007F:0BB8 00000000:0000 0A\n" +
		"   2: 0B00007F:9C40 00000000:0000 0A\n" +
		"   3: 00000000:0050 01020304:1234 01\n"
	got := parseListeners(table)
	if len(got) != 2 || got[0] != (Listener{8000, false}) || got[1] != (Listener{3000, true}) {
		t.Fatalf("%+v", got)
	}
}
