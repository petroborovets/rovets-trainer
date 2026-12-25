package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestTheme(t *testing.T) {
	r := ready(t)
	choose := func(theme, from string) (string, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", r.url+"/theme", strings.NewReader(url.Values{"theme": {theme}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", from)
		res, err := r.http.Do(req)
		page := r.read(res, err)
		return page, res.Request.URL.Path
	}

	// One switch for a light computer and one for a dark one.
	light, dark := `class="switch on-light" name="theme" value=`, `class="switch on-dark" name="theme" value=`
	off, on := ` role="switch" aria-checked="false"`, ` role="switch" aria-checked="true"`

	r.sees(r.open("/"), `data-theme="system"`, light+`"dark"`+off, dark+`"light"`+on)

	page, at := choose("dark", r.url+"/rules")
	r.sees(page, `data-theme="dark"`, light+`"system"`+on, dark+`"light"`+on)
	if at != "/rules" {
		t.Errorf("went to %s instead of back to the rules", at)
	}
	r.sees(r.open("/profile"), `data-theme="dark"`)

	page, _ = choose("pink", r.url+"/")
	r.sees(page, "Problem:", `data-theme="dark"`)

	page, _ = choose("light", r.url+"/")
	r.sees(page, `data-theme="light"`, light+`"dark"`+off, dark+`"system"`+off)

	page, _ = choose("system", r.url+"/")
	r.sees(page, `data-theme="system"`)
}

func TestPreviousPage(t *testing.T) {
	for from, want := range map[string]string{
		"":                                      "/",
		"http://127.0.0.1:8477/":                "/",
		"http://127.0.0.1:8477/profile":         "/profile",
		"http://127.0.0.1:8477/send":            "/",
		"http://127.0.0.1:8477/session/7":       "/session/7",
		"http://127.0.0.1:8477/session/7/steps": "/session/7",
		"https://evil.example//evil.example":    "/",
	} {
		r, _ := http.NewRequest("POST", "/theme", nil)
		r.Header.Set("Referer", from)
		if got := previousPage(r); got != want {
			t.Errorf("from %q got %q, want %q", from, got, want)
		}
	}
}
