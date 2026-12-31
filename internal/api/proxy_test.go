package api

import "testing"

func TestSlugFromHost(t *testing.T) {
	for host, want := range map[string]string{
		"blog.localhost:8081":      "blog",
		"BLOG.localhost":           "blog",
		"localhost:8081":           "",
		"a.blog.localhost":         "",
		"blog.localhost.evil.test": "",
		"evillocalhost":            "",
	} {
		got, ok := slugFromHost(host, "localhost")
		if ok != (want != "") || (ok && got != want) {
			t.Errorf("%s: got %q %v", host, got, ok)
		}
	}
}
