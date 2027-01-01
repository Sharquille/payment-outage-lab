// Package till is a checkout with a screen: a web page that takes payments with
// the test cards, and a report of the sales so far.
package till

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"payment-outage-lab/chip"
	"payment-outage-lab/look"
	"payment-outage-lab/pos"
	"payment-outage-lab/webguard"
)

//go:embed web
var web embed.FS

// Till serves the pages for one checkout.
type Till struct {
	Shop Shop

	client *pos.Client
	cards  map[string]*chip.Chip // by name
	online atomic.Bool
}

func New(client *pos.Client, cards map[string]*chip.Chip) *Till {
	return &Till{client: client, cards: cards}
}

// Run keeps the online light right, and sends offline sales and cancels while
// there is a line. It stops with ctx.
func (t *Till) Run(ctx context.Context, every time.Duration) {
	go repeat(ctx, every, func() { t.online.Store(t.client.Online(ctx)) })
	repeat(ctx, every, func() {
		waits := func(e pos.Entry) bool { return e.State != pos.NotPaid }
		if t.online.Load() && slices.ContainsFunc(t.client.Store.List(), waits) {
			if _, err := t.client.SendSaved(ctx); err != nil {
				t.client.Log.Error("offline sales not sent", "error", err.Error())
			}
		}
	})
}

func repeat(ctx context.Context, every time.Duration, do func()) {
	for ctx.Err() == nil {
		do()
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

func (t *Till) Handler() http.Handler {
	mux := http.NewServeMux()
	pages, err := fs.Sub(web, "web")
	if err != nil {
		panic(err) // the folder is built in
	}
	mux.Handle("GET /", http.FileServerFS(pages))
	look.Add(mux)
	mux.HandleFunc("GET /api/status", t.status)
	mux.HandleFunc("GET /api/sales", t.sales)
	mux.HandleFunc("POST /api/sales", t.pay)
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, t.client.NewSettings(context.WithoutCancel(r.Context())))
	})
	if t.Shop.Folder != "" {
		mux.Handle("GET /shop/", t.Shop.pages())
		mux.HandleFunc("POST /shop/pay", t.payOnline)
	}
	return webguard.Own(mux)
}

func (t *Till) status(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"terminal":      t.client.Terminal,
		"online":        t.online.Load(),
		"waiting_cents": t.client.Store.WaitingCents(),
		"has_settings":  t.client.Settings.Server != "",
		"tap_cents":     t.client.Limits.Tap,
	})
}

// sales lists every sale the checkout remembers, newest first.
func (t *Till) sales(w http.ResponseWriter, _ *http.Request) {
	list := t.client.Store.History()
	slices.Reverse(list)
	for i := range list {
		list[i].Sealed = nil
	}
	writeJSON(w, list)
}

func (t *Till) pay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Card  string `json:"card"`
		PIN   string `json:"pin"`
		Cents int64  `json:"cents"`
		Tap   bool   `json:"tap"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		http.Error(w, "request is not valid JSON", http.StatusBadRequest)
		return
	}
	card := t.cards[req.Card]
	if card == nil || req.Cents < 1 {
		http.Error(w, "a sale needs a test card and an amount", http.StatusBadRequest)
		return
	}
	t.charge(w, r, func(ctx context.Context, id string) (pos.Result, error) {
		if req.Tap {
			return t.client.Tap(ctx, id, card, req.Cents)
		}
		return t.client.Pay(ctx, id, card, req.PIN, req.Cents)
	})
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}
