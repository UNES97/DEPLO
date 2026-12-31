package deploy

import (
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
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
}

// Normalize trims input, fills defaults and rejects values that are unsafe to pass to git or Docker.
func (a *App) Normalize() error {
	a.Name = strings.TrimSpace(a.Name)
	a.RepoURL = strings.TrimSpace(a.RepoURL)
	a.Branch = strings.TrimSpace(a.Branch)
	a.Dockerfile = strings.TrimSpace(a.Dockerfile)
	a.HealthPath = strings.TrimSpace(a.HealthPath)
	if a.Dockerfile == "" {
		a.Dockerfile = "Dockerfile"
	}
	if a.HealthPath == "" {
		a.HealthPath = "/"
	}
	if Slug(a.Name) == "" || len(a.Name) > 60 {
		return errors.New("name must be 1 to 60 characters and contain a letter or number")
	}
	u, err := url.Parse(a.RepoURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("repository URL must start with https:// and must not contain credentials")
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
