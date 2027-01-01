// Package bank is a pretend card issuer: it holds accounts, checks PINs and
// cards, approves or declines sales, and undoes a charge when a cancel arrives.
package bank

import (
	"crypto/subtle"
	"fmt"
	"slices"
	"sync"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
)

const maxWrongPINs = 3

// maxSales is how many sales the bank remembers. It never forgets one, because
// the same sale could then be charged again. It refuses new ones instead.
const maxSales = 10_000

// Account is one customer's card at the bank.
type Account struct {
	Number  string   `json:"number"`
	Cents   int64    `json:"cents"`
	PIN     string   `json:"pin"`
	ChipKey []byte   `json:"chip_key"`
	Refuse  string   `json:"refuse,omitempty"`  // the code for every sale, such as for a stolen card
	Blocked []string `json:"blocked,omitempty"` // kinds of shop that the customer doesn't want
}

// Request is one sale as the bank sees it, with the PIN already unlocked.
type Request struct {
	Terminal, ID, Card string
	Cents              int64
	ShopKind           string
	PIN                string // empty if the chip checked it
	Proof              chip.Proof
	Saved              bool   // the card approved it offline, earlier
	Hold               bool   // only keep the money aside. Collect takes it later
	Online             bool   // an order in a web shop: no card, so no Proof and no PIN
	Confirmation       string // proof that the customer said yes in the bank's app
}

type account struct {
	Account
	held      int64 // money that is kept aside
	wrongPINs int
}

type saleKey struct{ terminal, id string }

type sale struct {
	card      string
	amount    int64
	code      string
	approval  string
	held      bool // kept aside, and not taken yet
	cancelled bool
}

// Ledger keeps balances and past sales in memory.
type Ledger struct {
	// In cents, and 0 is no limit.
	SaleLimit   int64 // the most that one sale may be
	TapLimit    int64 // the most that a card may pay without a PIN
	OnlineLimit int64 // the most that an online order may be without the customer's confirmation

	mu        sync.Mutex
	accounts  map[string]*account
	sales     map[saleKey]*sale
	approvals int
}

func NewLedger(accounts []Account) *Ledger {
	l := &Ledger{accounts: map[string]*account{}, sales: map[saleKey]*sale{}}
	for _, a := range accounts {
		l.accounts[a.Number] = &account{Account: a}
	}
	return l
}

// Balance returns a card's balance in cents.
func (l *Ledger) Balance(card string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.accounts[card]; a != nil {
		return a.Cents
	}
	return 0
}

// Charge takes the money at most once per terminal and sale ID. A repeat gets
// the first answer again.
func (l *Ledger) Charge(r Request) (code, approval string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	key := saleKey{r.Terminal, r.ID}
	if s := l.sales[key]; s != nil {
		switch {
		case s.cancelled:
			return cardmsg.InvalidSale, ""
		case s.card != r.Card || s.amount != r.Cents:
			return cardmsg.Duplicate, ""
		}
		return s.code, s.approval
	}

	a := l.accounts[r.Card]
	if a == nil {
		return cardmsg.UnknownCard, ""
	}
	if !cardAgreed(a, r) {
		// Not recorded, so a forged request can't use up a real sale's ID.
		return cardmsg.SecurityProblem, ""
	}
	if len(l.sales) >= maxSales {
		return cardmsg.BankUnavailable, ""
	}
	s := &sale{card: r.Card, amount: r.Cents}
	l.sales[key] = s
	if s.code = l.decide(a, r); s.code != cardmsg.Approved {
		return s.code, ""
	}
	l.approvals++
	s.approval = fmt.Sprintf("%06d", l.approvals)
	if s.held = r.Hold; s.held {
		a.held += r.Cents
	} else {
		a.Cents -= r.Cents
	}
	return s.code, s.approval
}

// Collect takes the money that a Charge kept aside, once.
func (l *Ledger) Collect(terminal, id, approval string, cents int64) (code string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	s := l.sales[saleKey{terminal, id}]
	if s == nil || s.cancelled || s.code != cardmsg.Approved || s.approval != approval || s.amount != cents {
		return cardmsg.InvalidSale
	}
	if s.held {
		a := l.accounts[s.card]
		a.held -= cents
		a.Cents -= cents
		s.held = false
	}
	return cardmsg.Approved
}

// decide looks for a reason to say no. A lost card is refused before its PIN is
// checked, so nobody can use one to find out the PIN.
func (l *Ledger) decide(a *account, r Request) string {
	switch {
	case a.Refuse != "":
		return a.Refuse
	case slices.Contains(a.Blocked, r.ShopKind):
		return cardmsg.NotForThisCard
	}
	if code := l.checkCustomer(a, r); code != cardmsg.Approved {
		return code
	}
	switch {
	case l.SaleLimit > 0 && r.Cents > l.SaleLimit:
		return cardmsg.OverLimit
	case a.Cents-a.held < r.Cents:
		return cardmsg.InsufficientFunds
	}
	return cardmsg.Approved
}

// cardAgreed checks that the card signed this exact sale, and that its answer
// fits how the sale arrived. In an online order there is no card to ask.
func cardAgreed(a *account, r Request) bool {
	if r.Online {
		return !r.Saved
	}
	want := chip.AskBank
	if r.Saved {
		want = chip.ApprovedOffline
	}
	return r.Proof.Decision == want &&
		chip.Verify(a.ChipKey, chip.Sale{ID: r.ID, Terminal: r.Terminal, Cents: r.Cents}, r.Proof)
}

// checkCustomer asks if it is really the customer who pays.
func (l *Ledger) checkCustomer(a *account, r Request) string {
	over := func(limit int64) bool { return limit > 0 && r.Cents > limit }
	switch {
	case r.Online:
		if over(l.OnlineLimit) && !chip.Confirmed(a.ChipKey, chip.Sale{ID: r.ID, Terminal: r.Terminal, Cents: r.Cents}, r.Confirmation) {
			return cardmsg.NeedsCheck
		}
		return cardmsg.Approved
	case r.Proof.PINCheck == chip.NoPIN:
		if over(l.TapLimit) {
			return cardmsg.NeedsCheck
		}
		return cardmsg.Approved
	}
	return a.checkPIN(r)
}

func (a *account) checkPIN(r Request) string {
	switch {
	case r.Proof.PINCheck == chip.PINCheckedHere:
		return cardmsg.Approved
	case a.wrongPINs >= maxWrongPINs:
		return cardmsg.PINBlocked
	case subtle.ConstantTimeCompare([]byte(r.PIN), []byte(a.PIN)) != 1:
		a.wrongPINs++
		return cardmsg.WrongPIN
	}
	a.wrongPINs = 0
	return cardmsg.Approved
}

// Cancel returns the money if the sale was charged, or lets go of it if it was held. It also remembers the
// cancel, so a sale that arrives after its own cancel is refused.
func (l *Ledger) Cancel(terminal, id string) (refunded int64) {
	l.mu.Lock()
	defer l.mu.Unlock()

	key := saleKey{terminal, id}
	s := l.sales[key]
	if s == nil {
		if len(l.sales) < maxSales { // a full bank refuses the sale anyway
			l.sales[key] = &sale{cancelled: true}
		}
		return 0
	}
	if !s.cancelled && s.code == cardmsg.Approved {
		if s.held {
			l.accounts[s.card].held -= s.amount
		} else {
			refunded = s.amount
			l.accounts[s.card].Cents += refunded
		}
	}
	s.cancelled = true
	return refunded
}
