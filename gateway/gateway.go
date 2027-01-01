// Package gateway is the payment processor: it checks requests from checkouts,
// stops duplicates, re-locks PINs for the bank, and passes sales and cancels on.
package gateway

import (
	"bytes"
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
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
	"payment-outage-lab/safefile"
)

const maxAmount = 999_999_999_999 // twelve digits, the size of field 4

// The one shop this payment processor works for.
const shopID = "PRACTICESHOP001"

// Groceries is a merchant category code: the card companies' number for a kind of shop.
const Groceries = "5411"

// debitCards start with these digits, and always pay with one message. Real payment
// companies get such a list from the card networks.
const debitCards = "55"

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
	toCollect    string     // the auth ID of money that the bank holds for the shop
	result       pos.Result // empty until the outcome is certain
}

// maxSales is how many sales the payment processor remembers. It never forgets one,
// because the same sale could then be charged again. It refuses new ones instead.
// The thieves of one drill make 5,000 an hour, and all of these take 14 MB.
const maxSales = 30_000

// Keys are the payment processor's secrets.
type Keys struct {
	PadBase []byte `json:"pad_base"` // every PIN pad's key comes from this one
	BankPIN []byte `json:"bank_pin"` // shared with the bank
	Open    []byte `json:"open"`     // opens offline sales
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

// used is what the payment processor still knows about a sale after a restart.
type used struct {
	Card   string `json:"card"` // its fingerprint
	Amount int64  `json:"amount"`
	// ToCollect is the auth ID of money that the bank still holds.
	ToCollect string `json:"to_collect,omitempty"`
}

// Gateway serves the checkout API.
type Gateway struct {
	// CheckStores refuses a checkout whose certificate doesn't carry its own
	// terminal ID. The web server must ask for the certificate.
	CheckStores bool
	// Acquirer is the payment processor's own number, for a switch.
	Acquirer string
	// ShopKind tells the issuing bank what the shop sells. See Groceries.
	ShopKind string
	// TwoMessages only asks for the money of a credit card at first, and collects
	// it later. See debitCards.
	TwoMessages bool
	// KeepProof keeps the proof that an online customer confirmed an order, instead of
	// passing it on to the bank.
	KeepProof bool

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
	added int // lines in the file since it was written as a whole
}

func New(keys Keys, bank *BankLine, log *slog.Logger) (*Gateway, error) {
	open, err := pos.SealingKey.NewPrivateKey(keys.Open)
	if err != nil {
		return nil, err
	}
	// The same key after a restart, or the fingerprints on the disk are useless.
	cards := Fingerprints(Fingerprints(keys.Open).Of("card fingerprints"))
	return &Gateway{ShopKind: Groceries, keys: keys, open: open, bank: bank, log: log, cards: cards, sales: map[saleKey]*sale{}}, nil
}

// Remember keeps the sale IDs that were used in a file, and reads the ones from
// before a restart. Without it, two banks could each be charged for one ID.
func (g *Gateway) Remember(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// A second payment processor would write over what this one knows.
	lock, err := safefile.Lock(file + ".lock")
	if err != nil {
		return fmt.Errorf("another payment processor is using %s: %w", file, err)
	}
	g.file, g.lock, g.used = file, lock, map[string]used{}
	text, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		lines := bytes.Split(text, []byte("\n"))
		for i, line := range lines { // each one adds to what is there, or changes it
			// A crash can cut the last line short. Its sale was never sent.
			if err := json.Unmarshal(line, &g.used); err != nil && (i == 0 || i < len(lines)-1) {
				return fmt.Errorf("%s: %w", file, err)
			}
		}
	}
	maps.DeleteFunc(g.used, func(_ string, u used) bool { return u.Amount == 0 })
	if err := safefile.Write(file, g.used); err != nil { // one whole line again
		return err
	}
	for key, u := range g.used {
		terminal, id, _ := strings.Cut(key, " ")
		// Nobody knows any more whether the bank answered.
		g.sales[saleKey{terminal, id}] = &sale{card: u.Card, amount: u.Amount, maybeCharged: true, toCollect: u.ToCollect}
	}
	return nil
}

// Close lets another payment processor use the file.
func (g *Gateway) Close() error { return g.lock.Close() }

// save writes down that a sale ID is used, or that it isn't if s has no amount.
func (g *Gateway) save(terminal, id string, s *sale) error {
	if g.file == "" {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	key, now := terminal+" "+id, used{s.card, s.amount, s.toCollect}
	if s.amount == 0 {
		delete(g.used, key)
	} else {
		g.used[key] = now
	}
	// Only this sale. Writing all of them again for each one wears out a disk.
	err := safefile.Append(g.file, map[string]used{key: now})
	if errors.Is(err, fs.ErrNotExist) {
		return safefile.Write(g.file, g.used)
	}
	// An offline sale adds two lines for each try, for as long as its bank is away.
	if g.added++; err == nil && g.added >= maxSales && safefile.Write(g.file, g.used) == nil {
		g.added = 0
	}
	return err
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

// find returns what is known about a sale, and starts to remember a new one. full
// means that there is no room for it, so it must not be charged.
func (g *Gateway) find(terminal, id string) (s *sale, full bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := saleKey{terminal, id}
	if s = g.sales[key]; s == nil {
		s, full = &sale{}, len(g.sales) >= maxSales
		if !full {
			g.sales[key] = s
		}
	}
	return s, full
}

func (g *Gateway) takeSale(w http.ResponseWriter, r *http.Request) {
	var req pos.SaleRequest
	if readJSON(w, r, &req) && g.knows(w, r, req.Terminal) {
		kind := cardmsg.Sale
		if g.TwoMessages && !strings.HasPrefix(req.Card, debitCards) {
			kind = cardmsg.Hold
		}
		g.askBank(w, req, kind)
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
		g.log.Warn("offline sale can't be opened", "terminal", forLog(saved.Terminal), "error", err.Error())
		http.Error(w, "this offline sale can't be opened", http.StatusUnprocessableEntity)
		return
	}
	if req.Entry != "" {
		http.Error(w, "only an inserted card can pay offline", http.StatusUnprocessableEntity)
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
			g.log.Warn("encrypted PIN can't be used", "sale", req.ID, "terminal", req.Terminal, "error", err.Error())
			http.Error(w, "the encrypted PIN can't be used", http.StatusBadRequest)
			return
		}
	}
	log := g.log.With("sale", req.ID, "terminal", req.Terminal)
	card := g.cards.Of(req.Card)

	s, full := g.find(req.Terminal, req.ID)
	if full {
		log.Error("sale not sent, because the list of sales is full")
		writeJSON(w, http.StatusOK, pos.Result{Status: pos.Offline, Code: cardmsg.BankUnavailable})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result.Status == pos.Cancelled {
		log.Info("repeat of a reversed sale")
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

	m := cardmsg.Message{
		Type: kind, Card: req.Card, ProcessingCode: cardmsg.Purchase, Amount: req.Amount,
		SaleID: req.ID, Terminal: req.Terminal, Currency: cardmsg.USD, PIN: pin, Chip: &req.Proof, Acquirer: g.Acquirer,
		Entry: cardmsg.ChipRead, ShopKind: g.ShopKind, ShopID: shopID, Shop: shop,
	}
	sent := []any{"cents", req.Amount, "card", "..." + req.Card[len(req.Card)-4:], "saved", kind == cardmsg.SavedSale}
	switch req.Entry {
	case pos.Tapped:
		m.Entry = cardmsg.Tapped
	case pos.Online:
		m.Entry, m.Chip, m.Confirmation = cardmsg.Online, nil, cardmsg.NotConfirmed
		proof := "none came"
		if req.Confirmation != "" {
			proof = "kept in our books"
			if !g.KeepProof {
				proof, m.Confirmation = "passed on", cardmsg.Confirmed+req.Confirmation
			}
		}
		sent = append(sent, "proof", proof)
	}
	log.Info("sale sent to bank", sent...)
	reply, err := g.bank.Send(&m)
	if m.Trace != "" {
		s.original = cardmsg.Original(m)
	}
	if err == nil && reply.Code == cardmsg.BankUnavailable {
		err = ErrNotSent // a switch says so when it can't reach the issuing bank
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
	case reply.Code == cardmsg.Duplicate && kind != cardmsg.SavedSale:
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
			if kind == cardmsg.Hold {
				s.toCollect = reply.Approval
				if err := g.save(req.Terminal, req.ID, s); err != nil {
					log.Error("after a restart, nobody will capture this sale", "error", err.Error())
				}
			}
		}
		log.Info("bank answered", "status", s.result.Status, "code", reply.Code, "approval", reply.Approval, "trace", m.Trace)
		writeJSON(w, http.StatusOK, s.result)
	}
}

// Collect fetches the money that the bank holds for the shop: at once, and then
// again and again, until stop is closed.
func (g *Gateway) Collect(every time.Duration, stop <-chan struct{}) {
	for wait := time.Duration(0); ; {
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
		if wait = every; !g.bank.Up() {
			wait = min(every, time.Second)
			continue
		}
		g.mu.Lock()
		sales := maps.Clone(g.sales)
		g.mu.Unlock()
		for key, s := range sales {
			g.collect(key, s)
		}
	}
}

func (g *Gateway) collect(key saleKey, s *sale) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.toCollect == "" {
		return
	}
	log := g.log.With("sale", key.id, "terminal", key.terminal)
	m := cardmsg.Message{
		Type: cardmsg.SavedSale, ProcessingCode: cardmsg.Purchase, Amount: s.amount, SaleID: key.id, Terminal: key.terminal,
		Currency: cardmsg.USD, Acquirer: g.Acquirer, ShopID: shopID, Approval: s.toCollect,
	}
	reply, err := g.bank.Send(&m)
	if err != nil || reply.Code == cardmsg.BankUnavailable {
		log.Warn("money not captured, will try again", "cents", s.amount)
		return
	}
	log.Info("money captured", "code", reply.Code, "cents", s.amount, "approval", s.toCollect, "trace", m.Trace)
	s.toCollect = ""
	if err := g.save(key.terminal, key.id, s); err != nil { // asking twice does no harm
		log.Error("not written down that this sale is captured", "error", err.Error())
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

	s, _ := g.find(req.Terminal, req.ID)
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
			err = errors.New("bank refused the reversal with code " + reply.Code)
		}
		if err != nil {
			log.Warn("reversal not confirmed", "error", err.Error())
			writeJSON(w, http.StatusGatewayTimeout, pos.Result{Status: pos.Unknown})
			return
		}
		s.result = pos.Result{Status: pos.Cancelled}
		if s.toCollect != "" {
			s.toCollect = ""
			if err := g.save(req.Terminal, req.ID, s); err != nil { // the bank won't pay a cancelled sale
				log.Error("not written down that this sale is reversed", "error", err.Error())
			}
		}
	}
	log.Info("reversal confirmed")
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
	case req.Entry != "" && req.Entry != pos.Tapped && req.Entry != pos.Online:
		return "nobody can pay that way"
	case len(req.Confirmation) > 64:
		return "the confirmation is too long"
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
