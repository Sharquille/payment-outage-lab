package webguard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOwn(t *testing.T) {
	page := Own(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		host, origin string
		want         int
	}{
		{"127.0.0.1:8080", "", 200}, {"localhost:8080", "http://localhost:8080", 200}, {"checkout:8080", "", 200}, {"checkout", "", 200},
		{"10.50.10.10:8080", "", 200}, {"[::1]:8080", "", 200},
		{"evil.example:8080", "", 403}, {"evil.example", "", 403}, {"127.0.0.1.evil.example:8080", "", 403}, {"localhost.:8080", "", 403},
		{"127.0.0.1:8080", "https://evil.example", 403},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1/", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		page.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s from %q: %d, want %d", c.host, c.origin, w.Code, c.want)
		}
	}
}

// The lab's own page shows these pages in a frame. Nobody else may: a website could lay
// its own buttons over them.
func TestOnlyThisComputerMayFrameIt(t *testing.T) {
	w := httptest.NewRecorder()
	Own(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/", nil))
	_, who, _ := strings.Cut(w.Header().Get("Content-Security-Policy"), "frame-ancestors ")
	who, _, _ = strings.Cut(who, ";")
	if who != "http://127.0.0.1:* http://localhost:*" {
		t.Errorf("may be framed by %q", who)
	}
	if got := w.Header().Get("X-Frame-Options"); got != "" {
		t.Errorf("X-Frame-Options is %q, and hides the page from the lab's own page too", got)
	}
}
