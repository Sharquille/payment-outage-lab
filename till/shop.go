package till

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"payment-outage-lab/chip"
	"payment-outage-lab/pos"
)

//go:embed shop
var shop embed.FS

// ShopFiles are the web shop's payment page and its scripts, as the shop approved
// them.
func ShopFiles() fs.FS {
	files, err := fs.Sub(shop, "shop")
	if err != nil {
		panic(err) // the folder is built in
	}
	return files
}

// Shop is the payment page for customers at home.
type Shop struct {
	Folder  string // empty if there is no web shop. It is read for every visitor, so a change counts at once
	Confirm bool   // customers have to say yes in their bank's app
	Policy  string // the Content-Security-Policy: what customers' browsers may load, and where they may send
}

// orderCents is the price of the one order in the web shop. The page shows it, but
// never decides it.
const orderCents = 41_75

func (s Shop) pages() http.Handler {
	files := http.StripPrefix("/shop", http.FileServerFS(os.DirFS(s.Folder)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// webguard has set the rule for the card terminal's own pages. This one is the shop's.
		w.Header().Del("Content-Security-Policy")
		if s.Policy != "" {
			w.Header().Set("Content-Security-Policy", s.Policy)
		}
		files.ServeHTTP(w, r)
	})
}

// payOnline pays for the order. The page may have to ask the customer first, and
// then it comes back with a yes. The security code is never kept.
func (t *Till) payOnline(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Number, Expires, Code string
		Confirmed             bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		http.Error(w, "request is not valid JSON", http.StatusBadRequest)
		return
	}
	var card *chip.Chip
	for _, c := range t.cards {
		if c.Number() == strings.ReplaceAll(req.Number, " ", "") {
			card = c
		}
	}
	if card == nil || req.Expires == "" || req.Code == "" {
		http.Error(w, "this shop needs a test card, with its date and its code", http.StatusBadRequest)
		return
	}
	if t.Shop.Confirm && !req.Confirmed {
		writeJSON(w, map[string]string{"status": "confirm"})
		return
	}
	t.charge(w, r, func(ctx context.Context, id string) (pos.Result, error) {
		return t.client.PayOnline(ctx, id, card, req.Confirmed, orderCents)
	})
}

// charge makes one sale, and answers with what became of it.
func (t *Till) charge(w http.ResponseWriter, r *http.Request, sell func(context.Context, string) (pos.Result, error)) {
	id := pos.NewSaleID()
	// Closing the page must not stop a sale halfway.
	result, err := sell(context.WithoutCancel(r.Context()), id)
	if err != nil {
		t.client.Log.Error("sale failed", "sale", id, "error", err.Error())
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, struct {
		ID string `json:"id"`
		pos.Result
	}{id, result})
}
