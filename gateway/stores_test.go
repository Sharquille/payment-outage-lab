package gateway

import (
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
	"payment-outage-lab/safefile"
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

// Each sale ID is written down before it is sent. An offline sale adds two lines for
// every try, so the file is made short again now and then.
func TestTheFileOfUsedSalesStaysShort(t *testing.T) {
	g := &Gateway{sales: map[saleKey]*sale{}}
	file := filepath.Join(t.TempDir(), "used-sales.json")
	if err := g.Remember(file); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	lines := func() int {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(text), "\n") + 1
	}
	save := func(id string, amount int64) {
		if err := g.save("STORE001", id, &sale{card: "0a", amount: amount}); err != nil {
			t.Fatal(err)
		}
	}
	save("PAID", 500)
	save("WAITING", 700)
	save("WAITING", 0)
	if n := lines(); n != 4 {
		t.Errorf("%d lines after three changes, want one more each time", n)
	}
	g.added = maxSales - 1
	save("LAST", 900)
	if n := lines(); n != 1 || g.added != 0 {
		t.Errorf("%d lines, %d added, after the file was full", n, g.added)
	}
	var kept map[string]used
	if err := safefile.Read(file, &kept); err != nil || len(kept) != 2 || kept["STORE001 PAID"].Amount != 500 || kept["STORE001 LAST"].Amount != 900 {
		t.Errorf("the file holds %v, %v", kept, err)
	}
}

// A payment processor that forgot a sale could charge it twice, so a full one
// refuses new sales and still knows the old ones.
func TestAFullPaymentProcessorRefusesNewSales(t *testing.T) {
	g := &Gateway{log: slog.New(slog.DiscardHandler), sales: map[saleKey]*sale{}} // no bank: asking it would crash
	paid := pos.Result{Status: pos.Approved, Code: "00"}
	g.sales[saleKey{"STORE001", "PAIDPAIDPAID"}] = &sale{card: g.cards.Of("4111111111111111"), amount: 100, result: paid}
	for i := range maxSales {
		g.find("STORE001", fmt.Sprint(i))
	}
	for id, want := range map[string]pos.Status{"PAIDPAIDPAID": pos.Approved, "NEWNEWNEWNEW": pos.Offline} {
		w := httptest.NewRecorder()
		g.askBank(w, pos.SaleRequest{ID: id, Terminal: "STORE001", Card: "4111111111111111", Amount: 100}, cardmsg.Sale)
		var got pos.Result
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Status != want {
			t.Errorf("%s: %+v, %v, want %s", id, got, err, want)
		}
	}
	if len(g.sales) != maxSales {
		t.Errorf("it remembers %d sales", len(g.sales))
	}
}
