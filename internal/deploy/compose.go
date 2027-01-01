package deploy

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Stack is a Compose file reduced to the settings DEPLO allows.
//
// DEPLO never hands the repository's file to Docker. It reads it here and builds every docker
// command itself, so a repository cannot ask for access to the host.
type Stack struct {
	// Services are in start order: every service comes after the ones it depends on.
	Services []*Service
	Warnings []string
}

type Service struct {
	Name      string
	Image     string
	Build     *Build
	Command   []string
	Entry     []string
	Env       map[string]string
	Mounts    []Mount
	Files     []CopyFile
	Ports     []int
	User      string
	Workdir   string
	Health    *Health
	DependsOn []string
	// WaitHealthy lists dependencies that must report healthy, not only be running.
	WaitHealthy []string
}

type Build struct {
	Context, Dockerfile, Target string // Context and Dockerfile are absolute paths inside the clone.
	Args                        map[string]string
}

// Mount is a named volume. Compose's anonymous volumes get a name from their service and path.
type Mount struct {
	Volume, Target string
	ReadOnly       bool
}

// CopyFile places a file or folder from the repository inside the container before it starts.
type CopyFile struct{ Source, Target string }

type Health struct {
	Command  string
	Interval string
	Retries  int
}

// ComposeNames are the file names looked for, in order.
var ComposeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// rebuilt names the folders a build fills with dependencies or output.
var rebuilt = []string{"node_modules", "vendor", "venv", ".venv", "dist", "build", "target", ".next"}

// forbidden keys would give a container control over the host.
var forbidden = []string{"privileged", "cap_add", "devices", "device_cgroup_rules", "network_mode", "pid", "ipc", "uts",
	"userns_mode", "security_opt", "cgroup", "cgroup_parent", "volumes_from", "runtime", "sysctls", "extends", "gpus", "cgroupns_mode"}

var (
	serviceRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,60}$`)
	volumeRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	interpRe  = regexp.MustCompile(`\$(?:(\$)|\{([A-Za-z_]\w*)(?:(:?[-?+])([^}]*))?\}|([A-Za-z_]\w*))`)
)

// interpolate replaces ${VAR} references from values. DEPLO's own environment is never consulted.
func interpolate(s string, values map[string]string, missing map[string]bool) (string, error) {
	var failed error
	out := interpRe.ReplaceAllStringFunc(s, func(match string) string {
		m := interpRe.FindStringSubmatch(match)
		if m[1] != "" {
			return "$"
		}
		name, op, fallback := m[2]+m[5], m[3], m[4]
		value, set := values[name]
		empty := !set || (strings.HasPrefix(op, ":") && value == "")
		switch strings.TrimPrefix(op, ":") {
		case "-":
			if empty {
				return fallback
			}
		case "+":
			if empty {
				return ""
			}
			return fallback
		case "?":
			if empty {
				missing[name] = true
				failed = fmt.Errorf("%s is required: %s", name, fallback)
			}
		default:
			if !set {
				missing[name] = true
			}
		}
		return value
	})
	return out, failed
}

// composeReader holds what is needed while reading one file.
type composeReader struct {
	// root is the clone and dir the folder of the Compose file, both absolute.
	root, dir string
	values    map[string]string
	missing   map[string]bool
	warnings  []string
	lenient   bool
}

func (c *composeReader) interpolate(s string) (string, error) {
	out, err := interpolate(s, c.values, c.missing)
	if err != nil && c.lenient {
		return out, nil
	}
	return out, err
}

// inside resolves a path written in the file and refuses anything that leaves the repository,
// including through a symlink.
func (c *composeReader) inside(name string) (string, bool, error) {
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "~") {
		return "", false, fmt.Errorf("%s points outside the repository", name)
	}
	full := filepath.Join(c.dir, filepath.FromSlash(name))
	if rel, err := filepath.Rel(c.root, full); err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return "", false, fmt.Errorf("%s points outside the repository", name)
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return full, false, nil
	}
	if rel, err := filepath.Rel(c.root, resolved); err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return "", false, fmt.Errorf("%s is a link that leaves the repository", name)
	}
	return resolved, true, nil
}

func (c *composeReader) text(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "", nil
	case string:
		return c.interpolate(v)
	case bool, int, int64, uint64, float64:
		return fmt.Sprint(v), nil
	}
	return "", errors.New("expected a single value")
}

// words accepts the list form or the string form of a command.
func (c *composeReader) words(v any) ([]string, error) {
	if s, ok := v.(string); ok {
		s, err := c.text(s)
		if err != nil {
			return nil, err
		}
		return shellWords(s)
	}
	list, ok := v.([]any)
	if v != nil && !ok {
		return nil, errors.New("expected a command")
	}
	var out []string
	for _, item := range list {
		s, err := c.text(item)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func shellWords(s string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, started = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if started {
				words, started = append(words, word.String()), false
				word.Reset()
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	if started {
		words = append(words, word.String())
	}
	return words, nil
}

// pairs accepts both {K: V} and ["K=V"].
func (c *composeReader) pairs(v any, out map[string]string) error {
	switch v := v.(type) {
	case nil:
	case map[string]any:
		for k, item := range v {
			if item == nil {
				if value, ok := c.values[k]; ok {
					out[k] = value
				}
				continue
			}
			s, err := c.text(item)
			if err != nil {
				return err
			}
			out[k] = s
		}
	case []any:
		for _, item := range v {
			s, err := c.text(item)
			if err != nil {
				return err
			}
			k, value, ok := strings.Cut(s, "=")
			if !ok {
				if value, ok = c.values[k]; !ok {
					continue
				}
			}
			out[k] = value
		}
	default:
		return errors.New("expected a list of variables")
	}
	return nil
}

func readDotenv(name string, into map[string]string) {
	f, err := os.Open(name)
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		k, v, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(scanner.Text()), "export "), "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if ok && envKeyRe.MatchString(k) {
			into[k] = v
		}
	}
}

// ReadStack loads the Compose file at file, relative to the clone at root. The variables set in
// DEPLO override the repository's .env file. It also returns the referenced names that have no value.
func ReadStack(root, file string, variables map[string]string) (*Stack, []string, error) {
	return readStack(root, file, variables, false)
}

// readStack with lenient set reports ${NAME:?} references as missing instead of failing,
// for looking at a repository before its variables have been entered.
func readStack(root, file string, variables map[string]string, lenient bool) (*Stack, []string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, err
	}
	c := &composeReader{root: root, dir: root, values: map[string]string{}, missing: map[string]bool{}, lenient: lenient}
	full, exists, err := c.inside(file)
	if err != nil || !exists {
		return nil, nil, fmt.Errorf("no Compose file found at %s", file)
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<10 {
		return nil, nil, errors.New("the Compose file is not a readable file under 512 KB")
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, nil, err
	}
	c.dir = filepath.Dir(full)
	if dotenv, ok, err := c.inside(".env"); err == nil && ok {
		readDotenv(dotenv, c.values)
	}
	for k, v := range variables {
		c.values[k] = v
	}

	var doc struct {
		Services map[string]map[string]any `yaml:"services"`
		Secrets  map[string]map[string]any `yaml:"secrets"`
		Configs  map[string]map[string]any `yaml:"configs"`
		Include  any                       `yaml:"include"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("the Compose file is not valid YAML: %w", err)
	}
	if doc.Include != nil {
		return nil, nil, errors.New("include is not supported; put the services in one file")
	}
	if len(doc.Services) == 0 || len(doc.Services) > 20 {
		return nil, nil, errors.New("the Compose file must define between 1 and 20 services")
	}

	services := map[string]*Service{}
	for name, raw := range doc.Services {
		if !serviceRe.MatchString(name) {
			return nil, nil, fmt.Errorf("unsupported service name %q", name)
		}
		// Services in a profile are optional, and Compose leaves them out unless asked.
		if profiles, ok := raw["profiles"].([]any); ok && len(profiles) > 0 {
			c.warnings = append(c.warnings, name+": skipped because it belongs to an optional profile")
			continue
		}
		s, err := c.service(name, raw, map[string]map[string]map[string]any{"secrets": doc.Secrets, "configs": doc.Configs})
		if err != nil {
			return nil, nil, fmt.Errorf("service %s: %w", name, err)
		}
		services[name] = s
	}

	stack := &Stack{Warnings: c.warnings}
	state := map[string]int{}
	var visit func(name string) error
	visit = func(name string) error {
		s, ok := services[name]
		if !ok {
			return fmt.Errorf("a service depends on %q, which is not defined", name)
		}
		switch state[name] {
		case 1:
			return errors.New("services depend on each other in a circle")
		case 2:
			return nil
		}
		state[name] = 1
		for _, dependency := range s.DependsOn {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		state[name] = 2
		stack.Services = append(stack.Services, s)
		return nil
	}
	names := make([]string, 0, len(services))
	for name := range services {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := visit(name); err != nil {
			return nil, nil, err
		}
	}
	missing := make([]string, 0, len(c.missing))
	for name := range c.missing {
		missing = append(missing, name)
	}
	slices.Sort(missing)
	return stack, missing, nil
}

func (c *composeReader) service(name string, raw map[string]any, top map[string]map[string]map[string]any) (*Service, error) {
	for _, key := range forbidden {
		if v, ok := raw[key]; ok && v != false && v != nil {
			return nil, fmt.Errorf("%q is not allowed because it gives access to the server", key)
		}
	}
	s := &Service{Name: name, Env: map[string]string{}}
	var err error

	if s.Image, err = c.text(raw["image"]); err != nil {
		return nil, err
	}
	if build := raw["build"]; build != nil {
		if s.Build, err = c.build(build); err != nil {
			return nil, err
		}
	} else if !imageRe.MatchString(s.Image) {
		return nil, errors.New("needs a valid image or a build section")
	}
	if s.Command, err = c.words(raw["command"]); err != nil {
		return nil, err
	}
	if s.Entry, err = c.words(raw["entrypoint"]); err != nil {
		return nil, err
	}
	if s.User, err = c.text(raw["user"]); err != nil {
		return nil, err
	}
	if s.Workdir, err = c.text(raw["working_dir"]); err != nil {
		return nil, err
	}

	files := []any{raw["env_file"]}
	if list, ok := raw["env_file"].([]any); ok {
		files = list
	}
	for _, item := range files {
		required := true
		if m, ok := item.(map[string]any); ok {
			item, required = m["path"], m["required"] != false
		}
		file, err := c.text(item)
		if err != nil {
			return nil, err
		}
		if file == "" {
			continue
		}
		full, exists, err := c.inside(file)
		if err != nil {
			return nil, err
		}
		if exists {
			readDotenv(full, s.Env)
		} else if required {
			c.warnings = append(c.warnings, name+": "+file+" is not in the repository; set its variables under Environment")
		}
	}
	if err := c.pairs(raw["environment"], s.Env); err != nil {
		return nil, err
	}

	if err := c.mounts(s, raw); err != nil {
		return nil, err
	}
	for _, kind := range []string{"secrets", "configs"} {
		list, _ := raw[kind].([]any)
		for _, item := range list {
			source, target := "", ""
			switch v := item.(type) {
			case string:
				source = v
			case map[string]any:
				source, _ = v["source"].(string)
				target, _ = v["target"].(string)
			}
			file, _ := top[kind][source]["file"].(string)
			if file == "" {
				return nil, fmt.Errorf("%s %q must come from a file in the repository", strings.TrimSuffix(kind, "s"), source)
			}
			full, exists, err := c.inside(file)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, fmt.Errorf("%s is not in the repository", file)
			}
			if target == "" {
				target = source
			}
			if !path.IsAbs(target) {
				if kind == "secrets" {
					target = "/run/secrets/" + target
				} else {
					target = "/" + target
				}
			}
			s.Files = append(s.Files, CopyFile{Source: full, Target: path.Clean(target)})
		}
	}

	for _, key := range []string{"ports", "expose"} {
		list, _ := raw[key].([]any)
		for _, item := range list {
			if port := c.port(item); port > 0 && !slices.Contains(s.Ports, port) {
				s.Ports = append(s.Ports, port)
			}
		}
	}

	// A service built here may declare its port only in its Dockerfile.
	if len(s.Ports) == 0 && s.Build != nil {
		if data, err := os.ReadFile(s.Build.Dockerfile); err == nil {
			if port := exposed(string(data)); port > 0 {
				s.Ports = []int{port}
			}
		}
	}

	switch deps := raw["depends_on"].(type) {
	case []any:
		for _, d := range deps {
			s.DependsOn = append(s.DependsOn, fmt.Sprint(d))
		}
	case map[string]any:
		for d, options := range deps {
			s.DependsOn = append(s.DependsOn, d)
			if m, ok := options.(map[string]any); ok && m["condition"] == "service_healthy" {
				s.WaitHealthy = append(s.WaitHealthy, d)
			}
		}
		slices.Sort(s.DependsOn)
		slices.Sort(s.WaitHealthy)
	}

	if check, ok := raw["healthcheck"].(map[string]any); ok && check["disable"] != true {
		s.Health, err = c.health(check)
	}
	return s, err
}

func (c *composeReader) build(v any) (*Build, error) {
	b := &Build{Args: map[string]string{}}
	contextPath, dockerfile := ".", "Dockerfile"
	var err error
	switch v := v.(type) {
	case string:
		if contextPath, err = c.text(v); err != nil {
			return nil, err
		}
	case map[string]any:
		for key, value := range v {
			switch key {
			case "context":
				contextPath, err = c.text(value)
			case "dockerfile":
				dockerfile, err = c.text(value)
			case "target":
				b.Target, err = c.text(value)
			case "args":
				err = c.pairs(value, b.Args)
			case "privileged", "entitlements", "additional_contexts", "ssh", "network", "secrets", "dockerfile_inline", "extra_hosts":
				err = fmt.Errorf("build option %q is not supported", key)
			}
			if err != nil {
				return nil, err
			}
		}
	default:
		return nil, errors.New("unsupported build section")
	}
	if strings.Contains(contextPath, "://") || strings.HasPrefix(contextPath, "git@") {
		return nil, errors.New("the build context must be a folder in the repository")
	}
	full, exists, err := c.inside(contextPath)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("build folder %s does not exist", contextPath)
	}
	b.Context = full

	// The Dockerfile is relative to the context and must stay in the repository too.
	rel, err := filepath.Rel(c.dir, filepath.Join(full, filepath.FromSlash(dockerfile)))
	if err != nil || filepath.IsAbs(dockerfile) {
		return nil, errors.New("the Dockerfile must be inside the repository")
	}
	file, exists, err := c.inside(filepath.ToSlash(rel))
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%s does not exist", dockerfile)
	}
	b.Dockerfile = file
	return b, nil
}

func (c *composeReader) mounts(s *Service, raw map[string]any) error {
	list, _ := raw["volumes"].([]any)
	for _, item := range list {
		source, target, readOnly, kind := "", "", false, ""
		switch v := item.(type) {
		case string:
			text, err := c.text(v)
			if err != nil {
				return err
			}
			parts := strings.Split(text, ":")
			switch len(parts) {
			case 1:
				target = parts[0]
			case 2, 3:
				source, target = parts[0], parts[1]
				readOnly = len(parts) == 3 && slices.Contains(strings.Split(parts[2], ","), "ro")
			default:
				return fmt.Errorf("unsupported volume %q", text)
			}
		case map[string]any:
			var err error
			kind, _ = v["type"].(string)
			if kind == "tmpfs" {
				continue
			}
			if source, err = c.text(v["source"]); err != nil {
				return err
			}
			if target, err = c.text(v["target"]); err != nil {
				return err
			}
			readOnly = v["read_only"] == true
		default:
			return errors.New("unsupported volume")
		}
		target = path.Clean(target)
		if !path.IsAbs(target) || target == "/" || strings.ContainsAny(target, ":,\x00") {
			return fmt.Errorf("volume target %q must be an absolute folder", target)
		}

		isPath := kind == "bind" || strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~")
		switch {
		case source == "":
			// Built dependencies must come from the new image, not from a volume kept from an earlier release.
			if s.Build == nil || !slices.Contains(rebuilt, path.Base(target)) {
				s.Mounts = append(s.Mounts, Mount{Volume: s.Name + target, Target: target, ReadOnly: readOnly})
			}
		case isPath:
			full, exists, err := c.inside(source)
			if err != nil {
				return fmt.Errorf("cannot mount %s: server folders are not available to applications", source)
			}
			switch {
			case exists:
				s.Files = append(s.Files, CopyFile{Source: full, Target: target})
			default:
				// A data folder that is not in the repository becomes a volume.
				s.Mounts = append(s.Mounts, Mount{Volume: "dir-" + path.Clean(source), Target: target, ReadOnly: readOnly})
			}
		case volumeRe.MatchString(source):
			s.Mounts = append(s.Mounts, Mount{Volume: source, Target: target, ReadOnly: readOnly})
		default:
			return fmt.Errorf("unsupported volume source %q", source)
		}
	}
	return nil
}

// port returns the container side of a ports or expose entry. Host ports are never published.
func (c *composeReader) port(v any) int {
	if m, ok := v.(map[string]any); ok {
		v = m["target"]
	}
	text, err := c.text(v)
	if err != nil {
		return 0
	}
	text, _, _ = strings.Cut(text, "/")
	parts := strings.Split(text, ":")
	last, _, _ := strings.Cut(parts[len(parts)-1], "-")
	port, err := strconv.Atoi(last)
	if err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}

func (c *composeReader) health(check map[string]any) (*Health, error) {
	h := &Health{Interval: "5s", Retries: 10}
	switch test := check["test"].(type) {
	case string:
		text, err := c.text(test)
		if err != nil {
			return nil, err
		}
		h.Command = text
	case []any:
		words, err := c.words(test)
		if err != nil || len(words) < 2 {
			return nil, err
		}
		switch words[0] {
		case "CMD-SHELL":
			h.Command = words[1]
		case "CMD":
			quoted := make([]string, 0, len(words)-1)
			for _, w := range words[1:] {
				quoted = append(quoted, "'"+strings.ReplaceAll(w, "'", `'\''`)+"'")
			}
			h.Command = strings.Join(quoted, " ")
		default:
			return nil, nil
		}
	default:
		return nil, nil
	}
	if s, ok := check["interval"].(string); ok && regexp.MustCompile(`^\d+(ms|s|m)$`).MatchString(s) {
		h.Interval = s
	}
	if n, ok := check["retries"].(int); ok && n > 0 && n <= 100 {
		h.Retries = n
	}
	return h, nil
}

// images that hold data and are never the public face of an application.
var backing = regexp.MustCompile(`(^|/)(postgres|postgis|mysql|mariadb|mongo|redis|valkey|memcached|rabbitmq|elasticsearch|clickhouse|kafka|zookeeper)([:@-]|$)`)

// WebService picks the service that should receive visitors, and its port.
func (s *Stack) WebService() (string, int) {
	score := func(v *Service) int {
		if len(v.Ports) == 0 || backing.MatchString(v.Image) && v.Build == nil {
			return 0
		}
		n := 1
		switch {
		case slices.Contains([]string{"proxy", "nginx", "frontend", "web"}, v.Name):
			n += 6
		case slices.Contains([]string{"app", "client", "ui", "server"}, v.Name):
			n += 4
		}
		if v.Ports[0] == 80 || v.Ports[0] == 3000 {
			n += 2
		}
		return n
	}
	best, name, port := 0, "", 0
	for _, v := range s.Services {
		// Later services depend on earlier ones, so on a tie the later one is nearer the visitor.
		if n := score(v); n > 0 && n >= best {
			best, name, port = n, v.Name, v.Ports[0]
		}
	}
	return name, port
}
