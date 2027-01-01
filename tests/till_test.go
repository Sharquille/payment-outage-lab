package tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"payment-outage-lab/chip"
	"payment-outage-lab/pos"
	"payment-outage-lab/till"
)

// openTill puts a screen on the lab's checkout.
func (l *lab) openTill(t *testing.T) *httptest.Server {
	t.Helper()
	page := till.New(l.checkout, map[string]*chip.Chip{"good": l.insert(t, goodCard), "bank": l.insert(t, bankCard), "empty": l.insert(t, emptyCard)})
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { page.Run(ctx, 20*time.Millisecond); close(stopped) }()
	server := httptest.NewServer(page.Handler())
	t.Cleanup(func() { stop(); <-stopped; server.Close() })
	return server
}

func get(t *testing.T, url string, into any) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s, %v", url, resp.Status, err)
	}
	if into != nil {
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatal(err)
		}
	}
	return string(body)
}

func buy(t *testing.T, server *httptest.Server, body string) (sale struct {
	ID     string
	Status pos.Status
}) {
	t.Helper()
	resp, err := http.Post(server.URL+"/api/sales", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&sale); err != nil {
		t.Fatal(resp.Status, err)
	}
	return sale
}

// waitFor asks until it hears what it wants.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting for %s", what)
		}
	}
}

func TestTillSellsThroughAnOutage(t *testing.T) {
	t.Parallel()
	l := start(t)
	server := l.openTill(t)
	var status struct {
		Online  bool
		Waiting int64 `json:"waiting_cents"`
	}
	online := func(want bool) func() bool {
		return func() bool { get(t, server.URL+"/api/status", &status); return status.Online == want }
	}
	report := func() (lines string) {
		var sales []pos.Entry
		get(t, server.URL+"/api/sales", &sales)
		for _, s := range sales {
			lines += s.Last4
			for _, step := range s.Steps {
				lines += " > " + step.State
			}
			lines += "\n"
		}
		return lines
	}

	waitFor(t, "the light to go on", online(true))
	if got := buy(t, server, `{"card":"good","pin":"`+pin+`","cents":1000}`); got.Status != pos.Approved {
		t.Errorf("got %+v, want approved", got)
	}
	buy(t, server, `{"card":"bank","pin":"918273","cents":1000}`)

	l.stopBank()
	waitFor(t, "the light to go off", online(false))
	if got := buy(t, server, `{"card":"good","pin":"`+pin+`","cents":2000}`); got.Status != pos.Saved {
		t.Errorf("got %+v, want saved", got)
	}
	buy(t, server, `{"card":"empty","pin":"`+pin+`","cents":300}`)
	buy(t, server, `{"card":"bank","pin":"`+pin+`","cents":400}`)
	if online(false)(); status.Waiting != 2300 {
		t.Errorf("waiting = %d cents, want 2300", status.Waiting)
	}
	everything := get(t, server.URL+"/api/sales", nil) // while two sealed sales are on the disk

	// Nobody touches the card terminal, and the offline sales still go out.
	l.startBank(t, l.bankAddr)
	want := "4444 > asked > offline\n0002 > asked > to send > not paid\n1111 > asked > to send > approved\n4444 > asked > declined\n1111 > asked > approved\n"
	waitFor(t, "the offline sales to be sent", func() bool { return report() == want })
	l.wantBalance(t, opening-3000)

	everything += get(t, server.URL+"/api/sales", nil) + l.logs.String()
	for _, secret := range []string{pin, "918273", goodCard, bankCard, emptyCard, "sealed"} {
		if strings.Contains(everything, secret) {
			t.Errorf("%q can be read in the report or the logs", secret)
		}
	}
}

// While one customer waits for a slow bank, the report and the light must still
// answer. If the page is closed meanwhile, the sale must still be finished.
func TestTillAnswersDuringASaleAndFinishesItWithoutThePage(t *testing.T) {
	t.Parallel()
	l := start(t)
	asked, answer := make(chan struct{}), make(chan struct{})
	next := l.checkout.HTTP.Transport
	l.checkout.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/sales" {
			close(asked)
			<-answer
		}
		return next.RoundTrip(r)
	})
	server := l.openTill(t)
	ctx, closePage := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/sales",
		strings.NewReader(`{"card":"good","pin":"`+pin+`","cents":1000}`))
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	<-asked
	state := func() string {
		var sales []pos.Entry
		get(t, server.URL+"/api/sales", &sales)
		return sales[0].State
	}
	if got := state(); got != pos.Asked {
		t.Errorf("state = %q, want %q", got, pos.Asked)
	}
	get(t, server.URL+"/api/status", nil)
	closePage()
	<-gone
	close(answer)
	waitFor(t, "the sale to be approved", func() bool { return state() == string(pos.Approved) })
	l.wantBalance(t, opening-1000)
}

func TestTillRefusesOtherWebsites(t *testing.T) {
	t.Parallel()
	l := start(t)
	server := l.openTill(t)
	for name, c := range map[string]struct {
		origin, body string
		want         int
	}{
		"another website":          {"https://shop.example", `{"card":"good","pin":"` + pin + `","cents":1000}`, http.StatusForbidden},
		"unknown card":             {server.URL, `{"card":"other","pin":"` + pin + `","cents":1000}`, http.StatusBadRequest},
		"no amount":                {server.URL, `{"card":"good","pin":"` + pin + `"}`, http.StatusBadRequest},
		"the card terminal's page": {server.URL, `{"card":"good","pin":"` + pin + `","cents":1000}`, http.StatusOK},
	} {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/sales", strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", c.origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: %s, want %d", name, resp.Status, c.want)
		}
	}
	l.wantBalance(t, opening-1000)
}
