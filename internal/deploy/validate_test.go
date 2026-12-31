package deploy

import "testing"

func TestNormalizeRejectsUnsafeInput(t *testing.T) {
	valid := App{Name: "My API", RepoURL: "https://github.com/a/b", Port: 3000}
	if err := valid.Normalize(); err != nil || valid.Dockerfile != "Dockerfile" {
		t.Fatalf("valid app rejected: %v", err)
	}
	for name, mutate := range map[string]func(*App){
		"file url":           func(a *App) { a.RepoURL = "file:///etc" },
		"ext transport":      func(a *App) { a.RepoURL = "ext::sh -c id" },
		"credentials in url": func(a *App) { a.RepoURL = "https://u:p@github.com/a/b" },
		"option as branch":   func(a *App) { a.Branch = "--upload-pack=id" },
		"escaping path":      func(a *App) { a.Dockerfile = "../Dockerfile" },
		"bad port":           func(a *App) { a.Port = 70000 },
		"tiny memory limit":  func(a *App) { a.MemoryMB = 8 },
		"endless timeout":    func(a *App) { a.HealthTimeout = 3600 },
	} {
		a := valid
		mutate(&a)
		if a.Normalize() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestValidateEnvRejectsLineInjection(t *testing.T) {
	if ValidateEnv(map[string]string{"A": "1\nB=2"}) == nil || ValidateEnv(map[string]string{"A B": "1"}) == nil {
		t.Fatal("unsafe variable accepted")
	}
}
