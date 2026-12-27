package gateway

import (
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A checkout with a real certificate must not be able to pose as another one.
func TestCheckoutCannotPoseAsAnother(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	line := OpenBankLine("127.0.0.1:1", Timing{Retry: time.Hour}, log)
	defer line.Close()
	g := &Gateway{bank: line, log: log, sales: map[saleKey]*sale{}, CheckStores: true}

	ask := func(path, body, owner string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.TLS = &tls.ConnectionState{}
		if owner != "" {
			r.TLS.PeerCertificates = []*x509.Certificate{{Subject: pkix.Name{CommonName: owner}}}
		}
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w.Code
	}
	const id = `{"id":"AAAAAAAAAAAA","terminal":"STORE001"`
	for path, body := range map[string]string{
		"/v1/sales":   id + `,"card":"4111111111111111","amount":100}`,
		"/v1/cancels": id + `}`,
	} {
		for _, owner := range []string{"STORE002", ""} {
			if code := ask(path, body, owner); code != http.StatusForbidden {
				t.Errorf("%s with certificate %q: %d, want 403", path, owner, code)
			}
		}
		if code := ask(path, body, "STORE001"); code == http.StatusForbidden {
			t.Errorf("%s refused the right checkout", path)
		}
	}
}
