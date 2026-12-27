// Package gateway is the payment company: it checks requests from checkouts,
// stops duplicates, re-locks PINs for the bank, and passes sales and cancels on.
package gateway

import (
	"crypto/hmac"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
	"payment-outage-lab/safefile"
)

const maxAmount = 999_999_999_999 // twelve digits, the size of field 4

// The one shop this payment company works for.
const (
	shopID   = "PRACTICESHOP001"
	shopKind = "5411" // groceries
)

var shop = cardmsg.Place("PRACTICE SHOP", "SAMPLETOWN", "NY", "US")

var (
	terminalFormat = regexp.MustCompile(`^[A-Z0-9]{8}$`)
	cardFormat     = regexp.MustCompile(`^[0-9]{13,19}$`)
)

type saleKey struct{ terminal, id string }

type sale struct {
	mu     sync.Mutex // held while the bank is asked, so repeats wait their turn
	card   string     // its fingerprint
	amount int64
	// maybeCharged is set once a request reached the bank and got no answer.
	maybeCharged bool
	original     string     // the last request that was sent, for field 90 of a cancel
	result       pos.Result // empty until the outcome is certain
}

// Keys are the payment company's secrets.
type Keys struct {
	PadBase []byte `json:"pad_base"` // every PIN pad's key comes from this one
	BankPIN []byte `json:"bank_pin"` // shared with the bank
	Open    []byte `json:"open"`     // opens saved sales
}

// Fingerprints tell two cards apart, even if their last four digits are the same,
// without keeping their numbers. Nobody can make one without the key.
type Fingerprints []byte

func NewFingerprints() Fingerprints {
	key := make([]byte, 32)
	rand.Read(key)
	return key
}

func (key Fingerprints) Of(card string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(card))
	return hex.EncodeToString(mac.Sum(nil))
}

// used is what the payment company still knows about a sale after a restart.
type used struct {
	Card   string `json:"card"` // its fingerprint
	Amount int64  `json:"amount"`
}

// Gateway serves the checkout API.
type Gateway struct {
	// CheckStores refuses a checkout whose certificate doesn't carry its own
	// terminal ID. The web server must ask for the certificate.
	CheckStores bool
	// Acquirer is the payment company's own number, for a switch.
	Acquirer string

	keys  Keys
	open  hpke.PrivateKey
	bank  *BankLine
	log   *slog.Logger
	cards Fingerprints
	mu    sync.Mutex
	sales map[saleKey]*sale
	file  string // where used sale IDs are kept, if anywhere
	lock  *os.File
	used  map[string]used
}

func New(keys Keys, bank *BankLine, log *slog.Logger) (*Gateway, error) {
	open, err := pos.SealingKey.NewPrivateKey(keys.Open)
	if err != nil {
		return nil, err
	}
	// The same key after a restart, or the fingerprints on the disk are useless.
	cards := Fingerprints(Fingerprints(keys.Open).Of("card fingerprints"))
	return &Gateway{keys: keys, open: open, bank: bank, log: log, cards: cards, sales: map[saleKey]*sale{}}, nil
}

// Remember keeps the sale IDs that were used in a file, and reads the ones from
// before a restart. Without it, two banks could each be charged for one ID.
func (g *Gateway) Remember(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// A second payment company would write over what this one knows.
	lock, err := safefile.Lock(file + ".lock")
	if err != nil {
		return fmt.Errorf("another payment company is using %s: %w", file, err)
	}
	g.file, g.lock, g.used = file, lock, map[string]used{}
	if err := safefile.Read(file, &g.used); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", file, err)
	}
	for key, u := range g.used {
		terminal, id, _ := strings.Cut(key, " ")
		// Nobody knows any more whether the bank answered.
		g.sales[saleKey{terminal, id}] = &sale{card: u.Card, amount: u.Amount, maybeCharged: true}
	}
	return nil
}

// Close lets another payment company use the file.
func (g *Gateway) Close() error { return g.lock.Close() }

// save writes down that a sale ID is used, or that it isn't if s has no amount.
func (g *Gateway) save(terminal, id string, s *sale) error {
	if g.file == "" {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if key := terminal + " " + id; s.amount == 0 {
		delete(g.used, key)
	} else {
		g.used[key] = used{s.card, s.amount}
	}
	return safefile.Write(g.file, g.used)
}

func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sales", g.takeSale)
	mux.HandleFunc("POST /v1/saved-sales", g.takeSavedSale)
	mux.HandleFunc("POST /v1/cancels", g.cancelSale)
	mux.HandleFunc("GET /v1/line", func(w http.ResponseWriter, _ *http.Request) {
		if !g.bank.Up() {
			http.Error(w, "no line to the bank", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func (g *Gateway) find(terminal, id string) *sale {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := saleKey{terminal, id}
	if g.sales[key] == nil {
		g.sales[key] = &sale{}
	}
	return g.sales[key]
}

func (g *Gateway) takeSale(w http.ResponseWriter, r *http.Request) {
	var req pos.SaleRequest
	if readJSON(w, r, &req) && g.knows(w, r, req.Terminal) {
		g.askBank(w, req, cardmsg.Sale)
	}
}

// takeSavedSale accepts a sale the card approved while the checkout was offline.
func (g *Gateway) takeSavedSale(w http.ResponseWriter, r *http.Request) {
	var saved pos.SavedSale
	if !readJSON(w, r, &saved) {
		return
	}
	req, err := saved.Open(g.open)
	if err != nil {
		g.log.Warn("saved sale can't be opened", "terminal", forLog(saved.Terminal), "error", err.Error())
		http.Error(w, "this saved sale can't be opened", http.StatusUnprocessableEntity)
		return
	}
	if g.knows(w, r, req.Terminal) {
		g.askBank(w, req, cardmsg.SavedSale)
	}
}

func (g *Gateway) knows(w http.ResponseWriter, r *http.Request, terminal string) bool {
	if !g.CheckStores {
		return true
	}
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 && r.TLS.PeerCertificates[0].Subject.CommonName == terminal {
		return true
	}
	g.log.Warn("checkout's certificate is for another terminal", "terminal", forLog(terminal), "from", r.RemoteAddr)
	http.Error(w, "this certificate is not for this terminal", http.StatusForbidden)
	return false
}

// forLog keeps whatever somebody typed in the wrong place out of the log. It
// could be a card number.
func forLog(terminal string) string {
	if !terminalFormat.MatchString(terminal) {
		return "not a terminal ID"
	}
	return terminal
}

func (g *Gateway) askBank(w http.ResponseWriter, req pos.SaleRequest, kind string) {
	if problem := check(req); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	pin := ""
	if req.PIN != nil {
		var err error
		if pin, err = pinlock.Relock(g.keys.PadBase, g.keys.BankPIN, req.Terminal, *req.PIN, req.Card); err != nil {
			g.log.Warn("locked PIN can't be used", "sale", req.ID, "terminal", req.Terminal, "error", err.Error())
			http.Error(w, "the locked PIN can't be used", http.StatusBadRequest)
			return
		}
	}
	log := g.log.With("sale", req.ID, "terminal", req.Terminal)
	card := g.cards.Of(req.Card)

	s := g.find(req.Terminal, req.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result.Status == pos.Cancelled {
		log.Info("repeat of a cancelled sale")
		writeJSON(w, http.StatusOK, s.result)
		return
	}
	reused := func() {
		log.Warn("sale ID reused with different details")
		http.Error(w, "this sale ID was already used for a different sale", http.StatusConflict)
	}
	if s.amount != 0 && (s.amount != req.Amount || s.card != card) {
		reused()
		return
	}
	if s.result.Status != "" {
		log.Info("repeat sale, first answer returned", "status", s.result.Status)
		writeJSON(w, http.StatusOK, s.result)
		return
	}
	if s.amount == 0 {
		s.amount, s.card = req.Amount, card
		if err := g.save(req.Terminal, req.ID, s); err != nil {
			s.amount, s.card = 0, ""
			log.Error("sale not sent, because its ID can't be saved", "error", err.Error())
			writeJSON(w, http.StatusOK, pos.Result{Status: pos.Offline, Code: cardmsg.BankUnavailable})
			return
		}
	}

	log.Info("sale sent to bank", "cents", req.Amount, "card", "..."+req.Card[len(req.Card)-4:], "saved", kind == cardmsg.SavedSale)
	m := cardmsg.Message{
		Type: kind, Card: req.Card, ProcessingCode: cardmsg.Purchase, Amount: req.Amount,
		SaleID: req.ID, Terminal: req.Terminal, Currency: cardmsg.USD, PIN: pin, Chip: &req.Proof, Acquirer: g.Acquirer,
		Entry: cardmsg.ChipRead, ShopKind: shopKind, ShopID: shopID, Shop: shop,
	}
	reply, err := g.bank.Send(&m)
	if m.Trace != "" {
		s.original = cardmsg.Original(m)
	}
	if err == nil && reply.Code == cardmsg.BankUnavailable {
		err = ErrNotSent // a switch says so when it can't reach the card's bank
	}
	switch {
	case errors.Is(err, ErrNotSent) && !s.maybeCharged:
		// Not stored: the same sale may be tried again once the bank is back.
		s.amount, s.card = 0, ""
		if err := g.save(req.Terminal, req.ID, s); err != nil {
			log.Error("sale ID can't be cleared", "error", err.Error())
		}
		log.Warn("bank unavailable", "error", err.Error())
		writeJSON(w, http.StatusOK, pos.Result{Status: pos.Offline, Code: cardmsg.BankUnavailable})
	case err != nil:
		s.maybeCharged = true
		log.Warn("no answer from bank, result unknown", "error", err.Error(), "trace", m.Trace)
		writeJSON(w, http.StatusGatewayTimeout, pos.Result{Status: pos.Unknown})
	case reply.Code == cardmsg.Duplicate && kind == cardmsg.Sale:
		// The bank remembers a sale from before the gateway restarted.
		s.amount, s.card = 0, ""
		if err := g.save(req.Terminal, req.ID, s); err != nil {
			log.Error("sale ID can't be cleared", "error", err.Error())
		}
		reused()
	default:
		s.result = pos.Result{Status: pos.Declined, Code: reply.Code}
		if reply.Code == cardmsg.Approved {
			s.result = pos.Result{Status: pos.Approved, Code: reply.Code, Approval: reply.Approval}
		}
		log.Info("bank answered", "status", s.result.Status, "code", reply.Code, "approval", reply.Approval, "trace", m.Trace)
		writeJSON(w, http.StatusOK, s.result)
	}
}

// cancelSale always asks the bank, even for a sale the gateway has no record
// of, because the gateway forgets its records when it restarts.
func (g *Gateway) cancelSale(w http.ResponseWriter, r *http.Request) {
	var req pos.CancelRequest
	if !readJSON(w, r, &req) {
		return
	}
	if !pos.ValidSaleID(req.ID) || !terminalFormat.MatchString(req.Terminal) {
		http.Error(w, "bad sale or terminal ID", http.StatusBadRequest)
		return
	}
	if !g.knows(w, r, req.Terminal) {
		return
	}
	log := g.log.With("sale", req.ID, "terminal", req.Terminal)

	s := g.find(req.Terminal, req.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result.Status != pos.Cancelled {
		amount := s.amount
		if amount == 0 && req.Amount > 0 && req.Amount <= maxAmount {
			amount = req.Amount // the gateway has restarted, and the checkout still knows
		}
		m := cardmsg.Message{
			Type: cardmsg.Cancel, ProcessingCode: cardmsg.Purchase, Amount: amount, SaleID: req.ID, Terminal: req.Terminal,
			Currency: cardmsg.USD, Acquirer: g.Acquirer, ShopID: shopID, Original: s.original,
		}
		if m.Original == "" {
			m.Original = cardmsg.Original(cardmsg.Message{Type: cardmsg.Sale})
		}
		reply, err := g.bank.Send(&m)
		if err == nil && reply.Code != cardmsg.Approved {
			err = errors.New("bank refused the cancel with code " + reply.Code)
		}
		if err != nil {
			log.Warn("cancel not confirmed", "error", err.Error())
			writeJSON(w, http.StatusGatewayTimeout, pos.Result{Status: pos.Unknown})
			return
		}
		s.result = pos.Result{Status: pos.Cancelled}
	}
	log.Info("cancel confirmed")
	writeJSON(w, http.StatusOK, s.result)
}

func check(req pos.SaleRequest) string {
	switch {
	case !pos.ValidSaleID(req.ID):
		return "sale ID must be 12 capital letters or digits"
	case !terminalFormat.MatchString(req.Terminal):
		return "terminal ID must be 8 capital letters or digits"
	case !cardFormat.MatchString(req.Card):
		return "card number must be 13 to 19 digits"
	case req.Amount < 1 || req.Amount > maxAmount:
		return "amount is out of range"
	}
	return ""
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		http.Error(w, "request is not valid JSON for this address", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
