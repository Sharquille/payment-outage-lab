// Package webguard protects web pages that have no sign-in from other websites
// open in the same browser.
package webguard

import (
	"net"
	"net/http"
	"strings"
)

// Own only answers a browser that opened the page by an address, or by a name
// without a dot, such as localhost or checkout. A website could point its own
// name at this computer, but a name on the internet has a dot.
func Own(pages http.Handler) http.Handler {
	// Without this, any website could press the page's buttons.
	own := http.NewCrossOriginProtection().Handler(pages)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host // no port
		}
		if strings.Contains(host, ".") && net.ParseIP(host) == nil {
			http.Error(w, "open this page by its address, such as 127.0.0.1", http.StatusForbidden)
			return
		}
		// The drills page, on the learner's own computer, shows these pages in a frame.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors http://127.0.0.1:* http://localhost:*")
		w.Header().Set("Cache-Control", "no-store")
		own.ServeHTTP(w, r)
	})
}
