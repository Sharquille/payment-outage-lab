// Package gateway is the payment company: it checks requests from checkouts,
// stops duplicates, re-locks PINs for the bank, and passes sales and cancels on.
package gateway

import (
	"crypto/hpke"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"sync"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
)

const maxAmount = 999_999_999_999 // twelve digits, the size of field 4

var (
	terminalFormat = regexp.MustCompile(`^[A-Z0-9]{8}$`)
	cardFormat     = regexp.MustCompile(`^[0-9]{13,19}$`)
)

type saleKey struct{ terminal, id string }

type sale struct {
	mu     sync.Mutex // held while the bank is asked, so repeats wait their turn
	last4  string
	amount int64
	// maybeCharged is set once a request reached the bank and got no answer.
	maybeCharged bool
	result       pos.Result // empty until the outcome is certain
}

// Keys are the payment company's secrets.
type Keys struct {
	PadBase []byte `json:"pad_base"` // every PIN pad's key comes from this one
	BankPIN []byte `json:"bank_pin"` // shared with the bank
	Open    []byte `json:"open"`     // opens saved sales
}

// Gateway serves the checkout API.
type Gateway struct {
	keys  Keys
	open  hpke.PrivateKey
	bank  *BankLine
	log   *slog.Logger
	mu    sync.Mutex
	sales map[saleKey]*sale
}

func New(keys Keys, bank *BankLine, log *slog.Logger) (*Gateway, error) {
	open, err := pos.SealingKey.NewPrivateKey(keys.Open)
	if err != nil {
		return nil, err
	}
	return &Gateway{keys: keys, open: open, bank: bank, log: log, sales: map[saleKey]*sale{}}, nil
}

func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sales", g.takeSale)
	mux.HandleFunc("POST /v1/saved-sales", g.takeSavedSale)
	mux.HandleFunc("POST /v1/cancels", g.cancelSale)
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
	if readJSON(w, r, &req) {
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
		g.log.Warn("saved sale can't be opened", "terminal", saved.Terminal, "error", err.Error())
		http.Error(w, "this saved sale can't be opened", http.StatusBadRequest)
		return
	}
	g.askBank(w, req, cardmsg.SavedSale)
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
	last4 := req.Card[len(req.Card)-4:]

	s := g.find(req.Terminal, req.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result.Status == pos.Cancelled {
		log.Info("repeat of a cancelled sale")
		writeJSON(w, http.StatusOK, s.result)
		return
	}
	if s.amount != 0 && (s.amount != req.Amount || s.last4 != last4) {
		log.Warn("sale ID reused with different details")
		http.Error(w, "this sale ID was already used for a different sale", http.StatusConflict)
		return
	}
	if s.result.Status != "" {
		log.Info("repeat sale, first answer returned", "status", s.result.Status)
		writeJSON(w, http.StatusOK, s.result)
		return
	}
	s.amount, s.last4 = req.Amount, last4

	log.Info("sale sent to bank", "cents", req.Amount, "card", "..."+last4, "saved", kind == cardmsg.SavedSale)
	reply, err := g.bank.send(cardmsg.Message{
		Type: kind, Card: req.Card, ProcessingCode: cardmsg.Purchase, Amount: req.Amount,
		SaleID: req.ID, Terminal: req.Terminal, Currency: cardmsg.USD, PIN: pin, Chip: &req.Proof,
	})
	switch {
	case errors.Is(err, errNotSent) && !s.maybeCharged:
		// Not stored: the same sale may be tried again once the bank is back.
		log.Warn("bank unavailable", "error", err.Error())
		writeJSON(w, http.StatusOK, pos.Result{Status: pos.Offline, Code: cardmsg.BankUnavailable})
	case err != nil:
		s.maybeCharged = true
		log.Warn("no answer from bank, result unknown", "error", err.Error())
		writeJSON(w, http.StatusGatewayTimeout, pos.Result{Status: pos.Unknown})
	default:
		s.result = pos.Result{Status: pos.Declined, Code: reply.Code}
		if reply.Code == cardmsg.Approved {
			s.result = pos.Result{Status: pos.Approved, Code: reply.Code, Approval: reply.Approval}
		}
		log.Info("bank answered", "status", s.result.Status, "code", reply.Code)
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
	log := g.log.With("sale", req.ID, "terminal", req.Terminal)

	s := g.find(req.Terminal, req.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result.Status != pos.Cancelled {
		reply, err := g.bank.send(cardmsg.Message{Type: cardmsg.Cancel, SaleID: req.ID, Terminal: req.Terminal})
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
