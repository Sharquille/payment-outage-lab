package cardswitch

import (
	"embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"slices"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/look"
	"payment-outage-lab/webguard"
)

//go:embed web
var web embed.FS

// Total adds up one kind of sale.
type Total struct {
	Approved int   `json:"approved"`
	Declined int   `json:"declined"` // or never answered
	Cents    int64 `json:"cents"`    // approved, less what was cancelled
}

// Totals adds up a journal by kind of sale.
func Totals(journal []Entry) map[string]Total {
	totals := map[string]Total{OnUs: {}, ThemOnUs: {}, UsOnThem: {}}
	paid := map[saleKey]bool{}
	for _, e := range journal {
		t, ok := totals[e.Kind]
		if !ok {
			continue
		}
		key, good := saleKey{e.Terminal, e.Sale}, e.Code == cardmsg.Approved
		switch {
		case e.Type == cardmsg.Cancel:
			if good && paid[key] {
				t.Cents -= e.Cents
				t.Approved--
				paid[key] = false
			}
		case good && !paid[key]:
			t.Approved++
			t.Cents += e.Cents
			paid[key] = true
		case !good:
			t.Declined++
		}
		totals[e.Kind] = t
	}
	return totals
}

func (s *Switch) entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.journal)
}

// Report serves the switch's journal and totals as a web page. It has no
// sign-in, so only listen on this computer.
func (s *Switch) Report() http.Handler {
	mux := http.NewServeMux()
	pages, err := fs.Sub(web, "web")
	if err != nil {
		panic(err) // the folder is built in
	}
	mux.Handle("GET /", http.FileServerFS(pages))
	look.Add(mux)
	mux.HandleFunc("GET /api/journal", func(w http.ResponseWriter, _ *http.Request) {
		journal := s.entries()
		banks := map[string]bool{}
		for name, line := range s.banks {
			banks[name] = line.Up()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"journal": append([]Entry{}, journal...), "totals": Totals(journal), "banks": banks})
	})
	mux.HandleFunc("GET /journal.csv", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="switch-journal.csv"`)
		out := csv.NewWriter(w)
		out.Write([]string{"time", "type", "kind", "card", "amount", "code", "auth number", "sale ID", "trace", "terminal", "shop", "acquirer", "bank", "milliseconds"})
		for _, e := range s.entries() {
			out.Write([]string{
				e.Time.Format(time.RFC3339Nano), e.Type, e.Kind, e.Card, fmt.Sprintf("%d.%02d", e.Cents/100, e.Cents%100),
				e.Code, e.Approval, e.Sale, e.Trace, e.Terminal, e.Shop, e.Acquirer, e.Bank, fmt.Sprint(e.Millis),
			})
		}
		out.Flush()
	})
	return webguard.Own(mux)
}
