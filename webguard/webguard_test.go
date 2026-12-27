package webguard

import (
	"net/http"
	"net/http/httptest"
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
