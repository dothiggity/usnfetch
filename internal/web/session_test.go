package web

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Changing the web password logs every other browser out (a cookie taken from one stops
// working too); the browser that changed it carries on with a new cookie.
func TestPasswordChangeEndsSessions(t *testing.T) {
	s := testServer(t)
	s.M.Settings.Web.PasswordHash = HashPassword("a long password")
	old := &http.Cookie{Name: cookieName, Value: s.makeSession()}
	if st, _, _ := s.do(t, call{method: "GET", path: "/api/status", remote: true, cookie: old}); st != 200 {
		t.Fatalf("logged in: %d", st)
	}
	st, code, h := s.do(t, call{method: "POST", path: "/api/settings/web-password", body: `{"current": "a long password", "new": "another long one"}`,
		ctype: "application/json", remote: true, cookie: old})
	if st != 200 {
		t.Fatalf("password change: %d %q", st, code)
	}
	if st, _, _ := s.do(t, call{method: "GET", path: "/api/status", remote: true, cookie: old}); st != 401 {
		t.Errorf("a session from before the change still works: %d", st)
	}
	var fresh *http.Cookie
	for _, c := range (&http.Response{Header: h}).Cookies() {
		if c.Name == cookieName {
			fresh = c
		}
	}
	if fresh == nil {
		t.Fatal("no new cookie for the browser that changed it")
	}
	if st, _, _ := s.do(t, call{method: "GET", path: "/api/status", remote: true, cookie: fresh}); st != 200 {
		t.Errorf("the new cookie: %d", st)
	}
}

// With --web (the UI from a folder, for design work) a static name is one file in that
// folder: ..\ (a Windows separator path.Base doesn't know) reads nothing outside it.
func TestStaticStaysInFolder(t *testing.T) {
	s := testServer(t)
	top := t.TempDir()
	ui := filepath.Join(top, "web")
	if err := os.MkdirAll(ui, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(ui, "app.css"), []byte("body{}"), 0o644)
	os.WriteFile(filepath.Join(top, "secret.json"), []byte(`{"secret": 1}`), 0o644)
	s.DevDir = ui
	if st, _, _ := s.do(t, call{method: "GET", path: "/static/app.css"}); st != 200 {
		t.Fatalf("the UI's own file: %d", st)
	}
	for _, p := range []string{"/static/..%5Csecret.json", "/static/..%2Fsecret.json", "/static/C:%5Cx"} {
		if st, _, _ := s.do(t, call{method: "GET", path: p}); st == 200 {
			t.Errorf("%s served a file outside the UI folder", p)
		}
	}
}

// A request a proxy on this computer passed on is someone else's: no way in without the
// password, and no opening folders here.
func TestProxiedIsNotLocal(t *testing.T) {
	s := testServer(t)
	if st, _, _ := s.do(t, call{method: "GET", path: "/api/status"}); st != 200 {
		t.Fatalf("this computer, no password: %d", st)
	}
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-Ip"} {
		if st, code, _ := s.do(t, call{method: "GET", path: "/api/status", hdr: map[string]string{h: "203.0.113.9"}}); st != 403 || code != "no_password" {
			t.Errorf("through a proxy (%s): %d %q, want 403 no_password", h, st, code)
		}
	}
}
