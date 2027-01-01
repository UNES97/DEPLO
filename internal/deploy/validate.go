package deploy

import (
	"errors"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	branchRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,199}$`)
	envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	slugRe   = regexp.MustCompile(`[^a-z0-9]+`)
)

// App holds the user-editable settings of an application.
type App struct {
	Name       string `json:"name"`
	RepoURL    string `json:"repoUrl"`
	Branch     string `json:"branch"`
	Dockerfile string `json:"dockerfile"`
	Port       int    `json:"port"`
	HealthPath string `json:"healthPath"`
	MemoryMB   int    `json:"memoryMb"`
	// HealthTimeout is how many seconds a new version has to pass its health check.
	HealthTimeout int `json:"healthTimeout"`
	// Image, when set, is a ready-made Docker image that is run instead of building a repository.
	Image string `json:"image"`
	// ComposeFile, when set, releases every service of that file; Service receives the visitors.
	ComposeFile string `json:"composeFile"`
	Service     string `json:"service"`
	// Volumes are folders inside the container whose contents survive deployments.
	Volumes    []string `json:"volumes"`
	Domain     string   `json:"domain"`
	AutoDeploy bool     `json:"autoDeploy"`
	Previews   bool     `json:"previews"`
	// PreviewEnv gives pull request previews the same environment variables as this application.
	PreviewEnv bool `json:"previewEnv"`
}

var (
	imageRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9._\-/:]{0,199}(@sha256:[a-f0-9]{64})?$`)
	domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

// Normalize trims input, fills defaults and rejects values that are unsafe to pass to git or Docker.
func (a *App) Normalize() error {
	a.Name = strings.TrimSpace(a.Name)
	a.RepoURL = strings.TrimSpace(a.RepoURL)
	a.Branch = strings.TrimSpace(a.Branch)
	a.Dockerfile = strings.TrimSpace(a.Dockerfile)
	a.HealthPath = strings.TrimSpace(a.HealthPath)
	a.Image = strings.TrimSpace(a.Image)
	a.ComposeFile, a.Service = strings.TrimSpace(a.ComposeFile), strings.TrimSpace(a.Service)
	if a.ComposeFile == "" {
		a.Service = ""
	} else if a.Image != "" || !filepath.IsLocal(a.ComposeFile) || !serviceRe.MatchString(a.Service) {
		return errors.New("a Compose application needs a file inside the repository and the service that receives visitors")
	}
	a.Domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(a.Domain), "."))
	if a.Domain != "" && (!domainRe.MatchString(a.Domain) || len(a.Domain) > 253) {
		return errors.New("domain must look like app.example.com, without https:// or a path")
	}
	volumes := []string{}
	for _, v := range a.Volumes {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		v = path.Clean(v)
		if !path.IsAbs(v) || v == "/" || strings.ContainsAny(v, ":,\r\n\x00") || slices.Contains(volumes, v) {
			return errors.New("each storage folder must be a different absolute path such as /app/uploads")
		}
		volumes = append(volumes, v)
	}
	a.Volumes = volumes
	if a.Dockerfile == "" {
		a.Dockerfile = "Dockerfile"
	}
	if a.HealthPath == "" {
		a.HealthPath = "/"
	}
	if a.MemoryMB == 0 {
		a.MemoryMB = 512
	}
	if a.HealthTimeout == 0 {
		a.HealthTimeout = 60
	}
	if a.MemoryMB < 64 || a.MemoryMB > 65536 {
		return errors.New("memory limit must be between 64 and 65536 MB")
	}
	if a.HealthTimeout < 5 || a.HealthTimeout > 600 {
		return errors.New("health check timeout must be between 5 and 600 seconds")
	}
	if Slug(a.Name) == "" || len(a.Name) > 60 {
		return errors.New("name must be 1 to 60 characters and contain a letter or number")
	}
	if a.Image != "" {
		if !imageRe.MatchString(a.Image) {
			return errors.New("image must be a name such as nginx:alpine or ghcr.io/owner/app:1.0")
		}
		a.RepoURL, a.Branch, a.AutoDeploy, a.Previews = "", "", false, false
	} else {
		u, err := url.Parse(a.RepoURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return errors.New("repository URL must start with https:// and must not contain credentials")
		}
	}
	if a.Branch != "" && !branchRe.MatchString(a.Branch) {
		return errors.New("branch name contains unsupported characters")
	}
	if !filepath.IsLocal(a.Dockerfile) {
		return errors.New("Dockerfile path must be inside the repository")
	}
	if a.Port < 1 || a.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if !strings.HasPrefix(a.HealthPath, "/") {
		return errors.New("health check path must start with /")
	}
	return nil
}

// Slug converts a name into a DNS label used for URLs, images and containers.
func Slug(name string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	return s
}

// ValidateEnv rejects variables that cannot be written to a Docker env file.
func ValidateEnv(env map[string]string) error {
	for k, v := range env {
		if !envKeyRe.MatchString(k) {
			return errors.New("invalid variable name: " + k)
		}
		if strings.ContainsAny(v, "\r\n\x00") {
			return errors.New("multi-line values are not supported: " + k)
		}
	}
	return nil
}
