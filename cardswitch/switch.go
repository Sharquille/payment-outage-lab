// Package cardswitch sits between payment processors and banks. It reads the
// first digits of a card number, sends the sale to the bank that issued the
// card, and writes down what everyone answered.
package cardswitch

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moov-io/iso8583"
	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/gateway"
	"payment-outage-lab/pinlock"
)

// The two banks the switch knows.
const (
	OurBank     = "our-bank"
	HarbourBank = "harbour-bank"
)

// Kinds of sale, by whose shop it was made in and whose card it is.
const (
	OnUs     = "on-us"      // our shop, our card
	ThemOnUs = "them-on-us" // our shop, their card
	UsOnThem = "us-on-them" // their shop, our card
)

// Timing is how patient the switch is with a bank. It must give up before the
// payment processor does, which waits 4 seconds.
var Timing = gateway.Timing{Answer: 3 * time.Second, Check: 2 * time.Second, Idle: 5 * time.Second, Retry: time.Second}

const quietLimit = 30 * time.Second

// Keys are the PIN keys the switch shares: one with our payment processor, and
// one with each bank.
type Keys struct {
	In    []byte            `json:"in"`
	Banks map[string][]byte `json:"banks"`
}

// Route sends cards that start with Digits to Bank.
type Route struct{ Digits, Bank string }

// ReadRoutes loads a file with a line for each route: first digits, bank.
func ReadRoutes(file string, banks map[string]*gateway.BankLine) (routes []Route, err error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comment, r.FieldsPerRecord, r.TrimLeadingSpace = '#', 2, true
	lines, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		if banks[line[1]] == nil || line[0] == "" || strings.Trim(line[0], "0123456789") != "" {
			return nil, fmt.Errorf("%s: %q should be first digits, then a bank's name", file, strings.Join(line, ","))
		}
		routes = append(routes, Route{line[0], line[1]})
	}
	return routes, nil
}

// Entry is one line of the switch's journal.
type Entry struct {
	Time     time.Time `json:"time"`
	Type     string    `json:"type"`
	Card     string    `json:"card"` // first six and last four digits only
	Cents    int64     `json:"cents"`
	Sale     string    `json:"sale"`
	Trace    string    `json:"trace"`
	Terminal string    `json:"terminal"`
	Shop     string    `json:"shop"`
	Acquirer string    `json:"acquirer"`
	Bank     string    `json:"bank"`
	Kind     string    `json:"kind"`
	Code     string    `json:"code"` // empty if the bank never answered
	Approval string    `json:"approval"`
	Millis   int64     `json:"millis"`

	original string // what the bank was sent, for field 90 of a cancel
	whose    string // the card's fingerprint
}

type saleKey struct{ terminal, id string }

// Switch routes card messages. Its journal is kept in memory.
type Switch struct {
	Keys Keys

	acquirer string // our payment processor
	routes   []Route
	banks    map[string]*gateway.BankLine
	log      *slog.Logger
	cards    gateway.Fingerprints

	mu      sync.Mutex
	journal []Entry
	sentTo  map[saleKey]Entry // so a cancel follows its sale
}

// New makes a switch for the payment processor with the given number.
func New(acquirer string, routes []Route, banks map[string]*gateway.BankLine, log *slog.Logger) *Switch {
	return &Switch{acquirer: acquirer, routes: routes, banks: banks, log: log, cards: gateway.NewFingerprints(), sentTo: map[saleKey]Entry{}}
}

// Serve accepts lines from payment processors until the listener is closed.
func (s *Switch) Serve(l net.Listener) error { return cardmsg.Serve(l, quietLimit, s.log, s.handle) }

func (s *Switch) handle(conn *connection.Connection, iso *iso8583.Message) {
	began := time.Now()
	m, err := cardmsg.Unpack(iso)
	if err != nil {
		s.log.Warn("unreadable message", "error", err.Error())
		return
	}
	reply := m
	reply.Card, reply.PIN, reply.Chip, reply.Entry, reply.ShopKind, reply.Shop, reply.Confirmation = "", "", nil, "", "", "", ""
	replyType := map[string]string{
		cardmsg.LineCheck: cardmsg.LineCheckReply, cardmsg.Sale: cardmsg.SaleReply,
		cardmsg.SavedSale: cardmsg.SavedSaleReply, cardmsg.Cancel: cardmsg.CancelReply,
	}[m.Type]
	switch {
	case replyType == "":
		s.log.Warn("unexpected message type", "type", m.Type)
		return
	case m.Type == cardmsg.LineCheck:
		reply.Code = cardmsg.Approved
	case m.Type != cardmsg.Cancel && s.full():
		s.log.Error("sale not passed on, because the journal is full", "sale", m.SaleID, "terminal", m.Terminal)
		reply.Code = cardmsg.BankUnavailable
	default:
		e := Entry{
			Time: began.UTC(), Type: m.Type, Card: mask(m.Card), Cents: m.Amount, Sale: m.SaleID,
			Trace: m.Trace, Terminal: m.Terminal, Shop: cardmsg.ShopName(m.Shop), Acquirer: m.Acquirer,
		}
		if m.Type == cardmsg.Cancel {
			e.Code = s.cancel(&e, m)
		} else {
			e.Bank = s.route(m.Card)
			e.Kind = s.kind(e)
			e.Code, e.Approval = s.pass(e, m)
		}
		e.Millis = time.Since(began).Milliseconds()
		s.write(e)
		if e.Code == "" {
			return // the payment processor treats silence as "unknown", and cancels
		}
		reply.Code, reply.Approval = e.Code, e.Approval
	}
	reply.Type = replyType
	out, err := cardmsg.Pack(reply)
	if err == nil {
		err = conn.Reply(out)
	}
	if err != nil {
		s.log.Warn("reply not sent", "sale", m.SaleID, "error", err.Error())
	}
}

// route picks the bank with the longest matching digits, as a router does with
// addresses.
func (s *Switch) route(card string) string {
	best := Route{}
	for _, r := range s.routes {
		if strings.HasPrefix(card, r.Digits) && len(r.Digits) > len(best.Digits) {
			best = r
		}
	}
	return best.Bank
}

func (s *Switch) kind(e Entry) string {
	switch ours := e.Acquirer == s.acquirer; {
	case ours && e.Bank == OurBank:
		return OnUs
	case ours && e.Bank != "":
		return ThemOnUs
	case e.Bank == OurBank:
		return UsOnThem
	}
	return "" // no route, or their card in their shop: none of our business
}

func (s *Switch) pass(e Entry, m cardmsg.Message) (code, approval string) {
	if e.Kind == "" {
		return cardmsg.NoRoute, ""
	}
	if m.PIN != "" {
		var err error
		if m.PIN, err = pinlock.Translate(s.Keys.In, s.Keys.Banks[e.Bank], m.PIN, m.Card); err != nil {
			return cardmsg.SecurityProblem, ""
		}
	}
	key := saleKey{m.Terminal, m.SaleID}
	e.original, e.whose = cardmsg.Original(cardmsg.Message{Type: m.Type}), s.cards.Of(m.Card)
	s.mu.Lock()
	first, repeat := s.sentTo[key]
	if !repeat {
		s.sentTo[key] = e
	}
	s.mu.Unlock()
	if repeat && (first.whose != e.whose || first.Cents != e.Cents || first.Bank != e.Bank) {
		// Another bank wouldn't know that the ID is used, and a cancel can only
		// go to one of them.
		return cardmsg.Duplicate, ""
	}
	if code, approval = s.ask(e.Bank, &m); code != cardmsg.BankUnavailable {
		e.original = cardmsg.Original(m)
		s.mu.Lock()
		s.sentTo[key] = e
		s.mu.Unlock()
	}
	return code, approval
}

func (s *Switch) ask(bank string, m *cardmsg.Message) (code, approval string) {
	reply, err := s.banks[bank].Send(m)
	switch {
	case errors.Is(err, gateway.ErrNotSent):
		return cardmsg.BankUnavailable, ""
	case err != nil:
		s.log.Warn("no answer from the bank", "sale", m.SaleID, "bank", bank, "error", err.Error())
		return "", ""
	}
	return reply.Code, reply.Approval
}

// cancel follows the sale to its bank. A switch that has restarted doesn't
// remember which one, so it tells both: a cancel can't do harm.
func (s *Switch) cancel(e *Entry, m cardmsg.Message) string {
	s.mu.Lock()
	sale, known := s.sentTo[saleKey{m.Terminal, m.SaleID}]
	s.mu.Unlock()
	if known {
		e.Card, e.Cents, e.Bank, e.Kind, e.Acquirer, e.Shop = sale.Card, sale.Cents, sale.Bank, sale.Kind, sale.Acquirer, sale.Shop
		m.Amount = sale.Cents
		m.Original = sale.original // the bank saw our trace number, not the payment processor's
		code, _ := s.ask(sale.Bank, &m)
		return code
	}
	m.Original = cardmsg.Original(cardmsg.Message{Type: cardmsg.Sale})
	for bank := range s.banks {
		if code, _ := s.ask(bank, &m); code != cardmsg.Approved {
			return code
		}
	}
	return cardmsg.Approved
}

const (
	// maxTries is the size of the journal at which a new try of the same thing
	// takes the place of an older one. A card terminal tries an offline sale every two
	// seconds, for as long as its bank is away.
	maxTries = 1000
	// maxEntries is the size at which the switch refuses new sales, as a real one
	// does when it can't write them down. Cancels still go to the bank.
	maxEntries = 10_000
)

func (s *Switch) full() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.journal) >= maxEntries
}

func (s *Switch) write(e Entry) {
	s.mu.Lock()
	if len(s.journal) >= maxTries && e.Code != cardmsg.Approved {
		if i := slices.IndexFunc(s.journal, func(old Entry) bool {
			return old.Type == e.Type && old.Sale == e.Sale && old.Terminal == e.Terminal && old.Code == e.Code
		}); i >= 0 {
			s.journal = slices.Delete(s.journal, i, i+1)
		}
	}
	if len(s.journal) < maxEntries {
		s.journal = append(s.journal, e)
	}
	s.mu.Unlock()
	s.log.Info("passed on", "sale", e.Sale, "terminal", e.Terminal, "type", e.Type, "card", e.Card, "cents", e.Cents,
		"acquirer", e.Acquirer, "bank", e.Bank, "kind", e.Kind, "code", e.Code, "approval", e.Approval, "trace", e.Trace,
		"shop", e.Shop, "millis", e.Millis)
}

func mask(card string) string {
	if len(card) < 13 {
		return ""
	}
	return card[:6] + strings.Repeat("*", len(card)-10) + card[len(card)-4:]
}
