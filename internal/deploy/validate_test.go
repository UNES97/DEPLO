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

func TestNormalizeNewSettings(t *testing.T) {
	app := App{Name: "Web", Image: "nginx:alpine", Port: 80, Volumes: []string{" /data/ ", ""}, Domain: "App.Example.com.", AutoDeploy: true}
	if err := app.Normalize(); err != nil || app.Volumes[0] != "/data" || len(app.Volumes) != 1 || app.Domain != "app.example.com" || app.AutoDeploy {
		t.Fatalf("unexpected result: %+v %v", app, err)
	}
	for name, mutate := range map[string]func(*App){
		"relative folder": func(a *App) { a.Volumes = []string{"data"} },
		"root folder":     func(a *App) { a.Volumes = []string{"/"} },
		"mount options":   func(a *App) { a.Volumes = []string{"/data:ro"} },
		"domain with url": func(a *App) { a.Domain = "https://a.example.com" },
		"option as image": func(a *App) { a.Image = "--privileged" },
	} {
		a := app
		mutate(&a)
		if a.Normalize() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestValidateNotifyURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://hooks.slack.com/services/a": true,
		"smtp://u:p@mail.test:587?to=a@b.co": true,
		"smtp://mail.test:587":               false,
		"http://example.test/hook":           false,
		"file:///etc/passwd":                 false,
	} {
		if (ValidateNotifyURL(raw) == nil) != ok {
			t.Errorf("%s: wanted accepted=%v", raw, ok)
		}
	}
}

func TestValidateEnvRejectsLineInjection(t *testing.T) {
	if ValidateEnv(map[string]string{"A": "1\nB=2"}) == nil || ValidateEnv(map[string]string{"A B": "1"}) == nil {
		t.Fatal("unsafe variable accepted")
	}
}
