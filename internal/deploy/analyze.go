package deploy

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Plan is what DEPLO understands about a repository before building it.
type Plan struct {
	Framework string `json:"framework"`
	Port      int    `json:"port"`
	MemoryMB  int    `json:"memoryMb"`
	Health    string `json:"healthPath"`
	Database  string `json:"database"`
	// HealthTimeout is longer for stacks that are slow to start.
	HealthTimeout int       `json:"healthTimeout"`
	Env           []EnvHint `json:"env"`
	Notes         []string  `json:"notes"`
	// Generated is the Dockerfile DEPLO builds with when the repository has none.
	Generated string `json:"dockerfile"`
	// Supported is false when there is neither a Dockerfile nor anything DEPLO knows how to build.
	Supported bool `json:"supported"`
	// Compose is set when the repository describes several services.
	Compose *ComposePlan `json:"compose"`
}

// ComposePlan is what a Compose file would run.
type ComposePlan struct {
	File     string           `json:"file"`
	Service  string           `json:"service"`
	Port     int              `json:"port"`
	Services []ComposeService `json:"services"`
	Env      []EnvHint        `json:"env"`
	// Recommended is true when the Compose file is the best way to run the repository.
	Recommended bool `json:"recommended"`
}

type ComposeService struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	Built bool   `json:"built"`
	Port  int    `json:"port"`
}

// EnvHint is a variable the code reads.
type EnvHint struct {
	Name     string `json:"name"`
	Example  string `json:"example"`
	Optional bool   `json:"optional"`
}

// repo reads files through os.Root, so a symlink cannot point DEPLO at files outside the clone.
type repo struct{ root *os.Root }

func (r repo) read(name string) string {
	f, err := r.root.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 512<<10))
	if err != nil {
		return ""
	}
	return string(data)
}

func (r repo) has(name string) bool {
	info, err := r.root.Stat(name)
	return err == nil && !info.IsDir()
}

var skipDirs = map[string]bool{"node_modules": true, ".git": true, "dist": true, "build": true, "vendor": true, "public": true,
	".next": true, "test": true, "tests": true, "__tests__": true, "venv": true, ".venv": true}

// sources lists code files, stopping early in very large repositories.
func (r repo) sources() []string {
	var files []string
	_ = fs.WalkDir(r.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != "." && (skipDirs[d.Name()] || strings.Count(p, "/") > 3) {
				return fs.SkipDir
			}
			return nil
		}
		switch path.Ext(p) {
		case ".js", ".ts", ".mjs", ".cjs", ".jsx", ".tsx", ".vue", ".py", ".go":
			if d.Type().IsRegular() && !strings.Contains(p, ".test.") && !strings.Contains(p, ".config.") {
				files = append(files, p)
			}
		}
		if len(files) >= 300 {
			return fs.SkipAll
		}
		return nil
	})
	return files
}

// Analyze inspects a cloned repository. dockerfile and composeFile are the paths the user configured;
// without a composeFile the usual names are looked for.
func Analyze(dir, dockerfile, composeFile string) (Plan, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Plan{}, err
	}
	defer root.Close()
	r := repo{root}
	p := Plan{Port: 3000, MemoryMB: 512, HealthTimeout: 60, Health: "/", Env: []EnvHint{}, Notes: []string{}, Supported: true}

	var code strings.Builder
	var files []string
	for _, f := range r.sources() {
		files = append(files, f)
		if code.Len() < 4<<20 {
			code.WriteString(r.read(f))
			code.WriteByte('\n')
		}
	}

	if r.has(dockerfile) {
		p.Framework = "Dockerfile"
		if port := exposed(r.read(dockerfile)); port > 0 {
			p.Port = port
		} else if port := codePort(code.String()); port > 0 {
			p.Port = port
		}
	} else if dockerfile == "Dockerfile" {
		switch {
		case r.has("package.json"):
			r.node(&p, code.String())
		case r.has("requirements.txt"):
			r.python(&p, files, code.String())
		case r.has("go.mod"):
			p.Framework, p.Port = "Go", 8080
			if port := codePort(code.String()); port > 0 {
				p.Port = port
			}
			p.Generated = "FROM golang:alpine AS build\nWORKDIR /src\nCOPY . .\nRUN CGO_ENABLED=0 go build -o /app .\n" +
				"FROM alpine\nRUN apk add --no-cache ca-certificates\nCOPY --from=build /app /app\nCMD [\"/app\"]\n"
		case r.has("index.html"):
			p.Framework, p.Port = "Static site", 80
			p.Generated = "FROM nginx:alpine\nCOPY . /usr/share/nginx/html\n" + nginx
		}
	}
	stack, note := composePlan(dir, composeFile)
	if note != "" {
		p.Notes = append(p.Notes, note)
	}
	if stack != nil {
		built := slices.ContainsFunc(stack.Services, func(s ComposeService) bool { return s.Built })
		stack.Recommended = composeFile != "" || p.Framework == "" || (p.Framework != "Dockerfile" && built)
		p.Compose = stack
	}
	if p.Framework == "" && p.Compose == nil {
		p.Supported = false
		p.Notes = append(p.Notes, "DEPLO does not know how to build this yet. Add a Dockerfile or a Compose file to the repository.")
		if r.has("composer.json") {
			p.Notes = append(p.Notes, "PHP projects need a Dockerfile for now.")
		}
		return p, nil
	}

	p.Env = r.variables(code.String())
	p.Database = r.database(p.Env)
	return p, nil
}

// composePlan summarises the Compose file. The note explains why an existing file cannot be used.
func composePlan(dir, file string) (*ComposePlan, string) {
	names := ComposeNames
	if file != "" {
		names = []string{file}
	}
	i := slices.IndexFunc(names, func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
		return err == nil
	})
	if i < 0 {
		if file != "" {
			return nil, "No Compose file found at " + file + "."
		}
		return nil, ""
	}
	stack, missing, err := readStack(dir, names[i], nil, true)
	if err != nil {
		return nil, names[i] + " cannot be used: " + err.Error() + "."
	}
	service, port := stack.WebService()
	// A file that only starts databases for local development is not a way to run the application.
	if service == "" {
		return nil, ""
	}
	plan := &ComposePlan{File: names[i], Service: service, Port: port, Services: []ComposeService{}, Env: []EnvHint{}}
	for _, s := range stack.Services {
		c := ComposeService{Name: s.Name, Image: s.Image, Built: s.Build != nil}
		if len(s.Ports) > 0 {
			c.Port = s.Ports[0]
		}
		plan.Services = append(plan.Services, c)
	}
	for _, name := range missing {
		plan.Env = append(plan.Env, EnvHint{Name: name})
	}
	return plan, ""
}

var (
	exposeRe   = regexp.MustCompile(`(?mi)^\s*EXPOSE\s+(\d{2,5})`)
	codePortRe = []*regexp.Regexp{
		regexp.MustCompile(`PORT\s*(?:\|\||\?\?)\s*['"]?(\d{2,5})`),
		regexp.MustCompile(`(?:getenv|environ\.get)\(\s*['"]PORT['"]\s*,\s*['"]?(\d{2,5})`),
		regexp.MustCompile(`\.listen\(\s*(?:\{\s*port\s*:\s*)?(\d{2,5})`),
		regexp.MustCompile(`\bport\s*=\s*(\d{4,5})\b`),
		regexp.MustCompile(`ListenAndServe\(\s*"[^"]*:(\d{2,5})"`),
	}
)

func exposed(dockerfile string) int {
	matches := exposeRe.FindAllStringSubmatch(dockerfile, -1)
	if len(matches) == 0 {
		return 0
	}
	port, _ := strconv.Atoi(matches[len(matches)-1][1])
	return port
}

func codePort(code string) int {
	for _, re := range codePortRe {
		if m := re.FindStringSubmatch(code); m != nil {
			port, _ := strconv.Atoi(m[1])
			return port
		}
	}
	return 0
}

// nginx serves a static folder on $PORT and sends unknown paths to index.html, as single-page apps expect.
const nginx = "RUN mkdir -p /etc/nginx/templates && printf 'server { listen ${PORT}; root /usr/share/nginx/html; " +
	"location / { try_files $uri $uri/ /index.html; } }\\n' > /etc/nginx/templates/default.conf.template\n"

func (r repo) node(p *Plan, code string) {
	var pkg struct {
		Main    string            `json:"main"`
		Scripts map[string]string `json:"scripts"`
		Deps    map[string]string `json:"dependencies"`
		Dev     map[string]string `json:"devDependencies"`
	}
	if json.Unmarshal([]byte(r.read("package.json")), &pkg) != nil {
		p.Notes = append(p.Notes, "package.json could not be read.")
		return
	}
	uses := func(name string) bool { return pkg.Deps[name] != "" || pkg.Dev[name] != "" }

	install, run := "npm install", "npm"
	switch {
	case r.has("pnpm-lock.yaml"):
		install, run = "corepack enable && pnpm install --frozen-lockfile", "pnpm"
	case r.has("yarn.lock"):
		install, run = "corepack enable && yarn install --frozen-lockfile", "yarn"
	case r.has("package-lock.json"):
		install = "npm ci || npm install"
	}
	build := []string{"FROM node:22-alpine AS build", "WORKDIR /app", "COPY . .", "RUN " + install}
	if pkg.Scripts["build"] != "" {
		build = append(build, "RUN "+run+" run build")
	}
	server := func(framework, start string) {
		p.Framework = framework
		p.Generated = strings.Join(append(build, "ENV NODE_ENV=production HOST=0.0.0.0 HOSTNAME=0.0.0.0", "CMD "+start), "\n") + "\n"
	}
	static := func(framework, out string) {
		p.Framework, p.Port = framework, 80
		p.Generated = strings.Join(build, "\n") + "\nFROM nginx:alpine\nCOPY --from=build /app/" + out + " /usr/share/nginx/html\n" + nginx
	}

	start := pkg.Scripts["start"]
	switch {
	case uses("next"):
		p.MemoryMB = 1024
		server("Next.js", run+" run start")
	case uses("nuxt"):
		p.MemoryMB = 1024
		server("Nuxt", "node .output/server/index.mjs")
	case uses("react-scripts"):
		static("Create React App", "build")
	// A front end has a bundler and nothing that serves it in production.
	case (uses("vite") || uses("astro") || uses("@vue/cli-service")) && pkg.Scripts["build"] != "" &&
		(start == "" || strings.HasPrefix(start, "vite") || strings.Contains(start, "vue-cli-service serve") || strings.HasPrefix(start, "astro dev")):
		name := "Vite"
		if uses("astro") {
			name = "Astro"
		}
		static(name+" static site", "dist")
	case start != "":
		server("Node.js", run+" run start")
	default:
		for _, entry := range []string{pkg.Main, "server.js", "index.js", "app.js", "src/server.js", "src/index.js"} {
			if entry != "" && r.has(path.Clean(entry)) {
				server("Node.js", "node "+strconv.Quote(path.Clean(entry)))
				break
			}
		}
		if p.Framework == "" && r.has("index.html") {
			p.Framework, p.Port = "Static site", 80
			p.Generated = "FROM nginx:alpine\nCOPY . /usr/share/nginx/html\n" + nginx
		}
	}
	if p.Port != 80 {
		if port := codePort(code); port > 0 {
			p.Port = port
		}
	}
}

var (
	fastapiRe = regexp.MustCompile(`(?m)^(\w+)\s*=\s*FastAPI\(`)
	flaskRe   = regexp.MustCompile(`(?m)^(\w+)\s*=\s*Flask\(`)
)

func (r repo) python(p *Plan, files []string, code string) {
	requirements := strings.ToLower(r.read("requirements.txt"))
	needs := func(name string) bool {
		return regexp.MustCompile(`(?m)^\s*` + name + `\b`).MatchString(requirements)
	}
	p.Port = 8000
	install, start := "pip install --no-cache-dir uv && uv pip install --system --no-cache -r requirements.txt", ""

	find := func(re *regexp.Regexp) (string, string) {
		for _, f := range files {
			if path.Ext(f) == ".py" {
				if m := re.FindStringSubmatch(r.read(f)); m != nil {
					return strings.ReplaceAll(strings.TrimSuffix(f, ".py"), "/", "."), m[1]
				}
			}
		}
		return "", ""
	}
	moduleRe := regexp.MustCompile(`^[\w.]+$`)

	switch {
	case needs("gradio"):
		p.Framework, p.Port, p.MemoryMB, p.HealthTimeout = "Gradio", 7860, 1024, 180
		if strings.Contains(strings.ReplaceAll(code, " ", ""), "share=True") {
			p.Notes = append(p.Notes, "This app calls launch(share=True), which also publishes it on a public gradio.live address. Remove that unless you want it.")
		}
		for _, f := range []string{"app.py", "main.py"} {
			if r.has(f) {
				// Gradio listens on localhost unless told otherwise.
				start = "GRADIO_SERVER_NAME=0.0.0.0 GRADIO_SERVER_PORT=$PORT python " + f
				break
			}
		}
	case needs("streamlit"):
		p.Framework, p.Port, p.HealthTimeout = "Streamlit", 8501, 180
		for _, f := range []string{"app.py", "main.py", "streamlit_app.py"} {
			if r.has(f) {
				start = "streamlit run " + f + " --server.port $PORT --server.address 0.0.0.0 --server.headless true"
				break
			}
		}
	case r.has("manage.py"):
		p.Framework = "Django"
		start = "python manage.py migrate && python manage.py runserver 0.0.0.0:$PORT"
	default:
		if module, name := find(fastapiRe); module != "" && moduleRe.MatchString(module) {
			p.Framework = "FastAPI"
			if !needs("uvicorn") {
				install += " && uv pip install --system --no-cache uvicorn"
			}
			start = "uvicorn " + module + ":" + name + " --host 0.0.0.0 --port $PORT"
		} else if module, name := find(flaskRe); module != "" && moduleRe.MatchString(module) {
			p.Framework = "Flask"
			start = "flask --app " + module + ":" + name + " run --host 0.0.0.0 --port $PORT"
		}
	}
	if start == "" {
		for _, f := range []string{"main.py", "app.py", "server.py", "bot.py"} {
			if r.has(f) {
				p.Framework, start = "Python", "python "+f
				if port := codePort(code); port > 0 {
					p.Port = port
				}
				break
			}
		}
	}
	if start == "" {
		p.Framework = ""
		p.Notes = append(p.Notes, "No Python entry point was found.")
		return
	}
	p.Generated = "FROM python:3.12-slim\nWORKDIR /app\nCOPY . .\nRUN " + install + "\nENV PYTHONUNBUFFERED=1\nCMD " + start + "\n"
}

var (
	envRe = regexp.MustCompile(`(?:process\.env\.|import\.meta\.env\.|process\.env\[['"]|os\.getenv\(\s*['"]|os\.environ(?:\.get\(|\[)\s*['"]|os\.Getenv\(\s*")([A-Z][A-Z0-9_]{1,60})`)
	// A fallback written next to the read means the variable can be left out.
	defaultRe = `(?:%s['"]?\]?\s*(?:\|\||\?\?)|%s['"]\s*,)`
	builtIn   = map[string]bool{"PORT": true, "HOST": true, "HOSTNAME": true, "NODE_ENV": true, "MODE": true, "DEV": true, "PROD": true,
		"SSR": true, "BASE_URL": true, "CI": true, "DEBUG": true, "PATH": true, "HOME": true, "PYTHONUNBUFFERED": true}
)

func (r repo) variables(code string) []EnvHint {
	hints := map[string]EnvHint{}
	for _, file := range []string{".env.example", ".env.sample", ".env.template", "env.example", "server/.env.example", "backend/.env.example"} {
		scanner := bufio.NewScanner(strings.NewReader(r.read(file)))
		for scanner.Scan() {
			name, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(scanner.Text()), "export "), "=")
			name, value = strings.TrimSpace(name), strings.Trim(strings.TrimSpace(value), `"'`)
			if ok && envKeyRe.MatchString(name) && !builtIn[name] {
				hints[name] = EnvHint{Name: name, Example: value}
			}
		}
	}
	for _, m := range envRe.FindAllStringSubmatch(code, -1) {
		name := m[1]
		if builtIn[name] {
			continue
		}
		hint := hints[name]
		hint.Name = name
		if regexp.MustCompile(strings.ReplaceAll(defaultRe, "%s", regexp.QuoteMeta(name))).MatchString(code) {
			hint.Optional = true
		}
		hints[name] = hint
	}
	list := []EnvHint{}
	for _, h := range hints {
		list = append(list, h)
	}
	slices.SortFunc(list, func(a, b EnvHint) int { return strings.Compare(a.Name, b.Name) })
	return list[:min(len(list), 40)]
}

func (r repo) database(env []EnvHint) string {
	manifest := strings.ToLower(r.read("package.json") + "\n" + r.read("requirements.txt") + "\n" + r.read("prisma/schema.prisma"))
	compose := strings.ToLower(r.read("docker-compose.yml") + "\n" + r.read("compose.yaml"))
	matches := func(pattern string) bool {
		return regexp.MustCompile(pattern).MatchString(manifest)
	}
	image := func(name string) bool { return regexp.MustCompile(`image:\s*["']?` + name).MatchString(compose) }
	hasName := func(prefix string) bool {
		return slices.ContainsFunc(env, func(h EnvHint) bool { return strings.HasPrefix(h.Name, prefix) })
	}
	switch {
	case matches(`"(pg|postgres)"\s*:|(?m)^(psycopg|psycopg2|psycopg2-binary|asyncpg)\b|provider\s*=\s*"postgresql"`) || image("postgres"):
		return "postgres"
	case matches(`"(mysql|mysql2)"\s*:|(?m)^(pymysql|mysqlclient|mysql-connector-python)\b|provider\s*=\s*"mysql"`) || image("(mysql|mariadb)") || hasName("MYSQL_"):
		return "mysql"
	case matches(`"(redis|ioredis)"\s*:|(?m)^redis\b`) || image("redis") || hasName("REDIS_"):
		return "redis"
	}
	return ""
}
