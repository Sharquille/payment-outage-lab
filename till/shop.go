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
	Folder string // empty if there is no web shop. It is read for every visitor, so a change counts at once
	Policy string // the Content-Security-Policy: what customers' browsers may load, and where they may send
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

// payOnline pays for the order. The lab's banks only take cards with a chip, so
// this uses the test card's own chip and PIN. It never keeps the security code.
func (t *Till) payOnline(w http.ResponseWriter, r *http.Request) {
	var req struct{ Number, Expires, Code string }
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
	t.charge(w, r, card, "1234", orderCents)
}

// charge makes one sale, and answers with what became of it.
func (t *Till) charge(w http.ResponseWriter, r *http.Request, card *chip.Chip, pin string, cents int64) {
	id := pos.NewSaleID()
	// Closing the page must not stop a sale halfway.
	result, err := t.client.Pay(context.WithoutCancel(r.Context()), id, card, pin, cents)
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
