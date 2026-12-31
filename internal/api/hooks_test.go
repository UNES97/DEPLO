package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/UNES97/DEPLO/internal/db"
	"github.com/UNES97/DEPLO/internal/deploy"
	"github.com/UNES97/DEPLO/internal/secret"
)

func TestWebhookPushAndPreviews(t *testing.T) {
	base := os.Getenv("DEPLO_TEST_DATABASE_URL")
	if base == "" || runtime.GOOS == "windows" {
		t.Skip("needs DEPLO_TEST_DATABASE_URL and a Unix shell")
	}
	ctx := context.Background()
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

	// A docker command that succeeds and reports nothing.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	box, err := secret.NewBox(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{DB: pool, Engine: deploy.NewEngine(pool, box, ""), AppURL: "http://{slug}.localhost", BaseDomain: "localhost"}
	var id int64
	err = pool.QueryRow(ctx, `INSERT INTO apps (name, slug, repo_url, port, auto_deploy, previews, webhook_secret)
		VALUES ('Web', 'web', 'https://github.com/a/web', 3000, true, true, $1) RETURNING id`, box.Seal("hush")).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	handler := wrap(s.hook)

	send := func(event, key, body string) (int, string) {
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write([]byte(body))
		r := httptest.NewRequest(http.MethodPost, "/api/hooks/1", strings.NewReader(body))
		r.SetPathValue("id", "1")
		r.Header.Set("X-GitHub-Event", event)
		r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	count := func(sql string) (n int) {
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	push := func(branch string) string {
		return `{"ref":"refs/heads/` + branch + `","repository":{"full_name":"a/web","default_branch":"main"}}`
	}
	if code, _ := send("push", "wrong", push("main")); code != http.StatusUnauthorized || count(`SELECT count(*) FROM deployments`) != 0 {
		t.Fatalf("unsigned push was accepted: %d", code)
	}
	send("push", "hush", push("other"))
	if count(`SELECT count(*) FROM deployments`) != 0 {
		t.Fatal("a push to another branch deployed")
	}
	send("push", "hush", push("main"))
	send("push", "hush", push("main"))
	if n := count(`SELECT count(*) FROM deployments WHERE trigger='push'`); n != 1 {
		t.Fatalf("expected one waiting deployment, got %d", n)
	}

	pull := func(action, repo string) string {
		return `{"action":"` + action + `","number":7,"repository":{"full_name":"a/web"},` +
			`"pull_request":{"head":{"ref":"feature","repo":{"full_name":"` + repo + `"}}}}`
	}
	send("pull_request", "hush", pull("opened", "stranger/web"))
	if count(`SELECT count(*) FROM apps WHERE preview_of IS NOT NULL`) != 0 {
		t.Fatal("a fork was built")
	}
	send("pull_request", "hush", pull("opened", "a/web"))
	if count(`SELECT count(*) FROM apps WHERE preview_pr=7 AND branch='feature' AND env='' AND slug='web-pr-7'`) != 1 {
		t.Fatal("preview was not created as expected")
	}
	send("pull_request", "hush", pull("closed", "a/web"))
	if count(`SELECT count(*) FROM apps WHERE preview_of IS NOT NULL`) != 0 {
		t.Fatal("closing the pull request should remove the preview")
	}
}
