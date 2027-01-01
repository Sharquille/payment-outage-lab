package bank

import (
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/moov-io/iso8583"
	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
	"payment-outage-lab/pinlock"
)

// Settings is what the bank reads when it starts.
type Settings struct {
	PINKey   []byte    `json:"pin_key"` // shared with the payment processor
	Accounts []Account `json:"accounts"`
}

// Server answers ISO 8583 messages. Lines stay open, and carry many sales.
type Server struct {
	Ledger *Ledger
	PINKey []byte
	Log    *slog.Logger
	// LoseReplies makes the bank do the work but stay silent for this many
	// sales, to imitate a line that fails before the answer gets back.
	LoseReplies atomic.Int64
	// HangUpAfter is how long a line may be silent.
	HangUpAfter time.Duration
	// Member is the only number that may sign on. Without it, nobody has to.
	Member string

	signedOn atomic.Pointer[connection.Connection] // a member has one line at a time
}

// Serve accepts lines until the listener is closed, then hangs them all up.
func (s *Server) Serve(l net.Listener) error {
	return cardmsg.Serve(l, s.HangUpAfter, s.Log, s.handle)
}

func (s *Server) handle(conn *connection.Connection, iso *iso8583.Message) {
	m, err := cardmsg.Unpack(iso)
	if err != nil {
		s.Log.Warn("unreadable message", "error", err.Error())
		return
	}
	log := s.Log.With("sale", m.SaleID, "terminal", m.Terminal)
	request := m
	m.Card, m.PIN, m.Chip, m.Entry, m.ShopKind, m.Shop, m.Confirmation = "", "", nil, "", "", "", "" // the reply doesn't need them

	switch m.Type {
	case cardmsg.LineCheck:
		m.Type, m.Code = cardmsg.LineCheckReply, cardmsg.Approved
		if m.LineCheck == cardmsg.SignOn && s.Member != "" {
			if m.Acquirer == s.Member {
				s.signedOn.Store(conn)
			} else {
				m.Code = cardmsg.NotAllowed
			}
			s.Log.Info("sign-on answered", "code", m.Code, "member", m.Acquirer)
		}
	case cardmsg.Sale, cardmsg.Hold, cardmsg.SavedSale:
		m.Type = map[string]string{
			cardmsg.Sale: cardmsg.SaleReply, cardmsg.Hold: cardmsg.HoldReply, cardmsg.SavedSale: cardmsg.SavedSaleReply,
		}[m.Type]
		if s.Member != "" && s.signedOn.Load() != conn {
			m.Code = cardmsg.BankUnavailable
			log.Warn("sale turned away, because nobody signed on", "code", m.Code, "trace", m.Trace, "cents", m.Amount)
			break
		}
		if request.Type == cardmsg.SavedSale && request.Approval != "" {
			m.Code = s.Ledger.Collect(m.Terminal, m.SaleID, m.Approval, m.Amount)
			log.Info("money captured", "code", m.Code, "approval", m.Approval, "trace", m.Trace, "cents", m.Amount)
			break
		}
		m.Code, m.Approval = s.charge(request)
		log.Info("sale answered", "code", m.Code, "approval", m.Approval, "trace", m.Trace, "cents", m.Amount, "balance", s.Ledger.Balance(request.Card),
			"pin", pinChecker(request), "saved", request.Type == cardmsg.SavedSale,
			"only_held", request.Type == cardmsg.Hold && m.Code == cardmsg.Approved)
		if s.LoseReplies.Add(-1) >= 0 {
			log.Warn("reply lost")
			return
		}
	case cardmsg.Cancel:
		m.Type, m.Code = cardmsg.CancelReply, cardmsg.Approved
		log.Info("reversal confirmed", "refunded", s.Ledger.Cancel(m.Terminal, m.SaleID),
			"trace", m.Trace, "original_trace", cardmsg.OriginalTrace(m.Original))
	default:
		log.Warn("unexpected message type", "type", m.Type)
		return
	}
	reply, err := cardmsg.Pack(m)
	if err == nil {
		err = conn.Reply(reply)
	}
	if err != nil {
		log.Warn("reply not sent", "error", err.Error())
	}
}

func (s *Server) charge(m cardmsg.Message) (code, approval string) {
	online := m.Entry == cardmsg.Online
	if m.Chip == nil && !online {
		return cardmsg.SecurityProblem, ""
	}
	r := Request{
		Terminal: m.Terminal, ID: m.SaleID, Card: m.Card, Cents: m.Amount, ShopKind: m.ShopKind,
		Saved: m.Type == cardmsg.SavedSale, Hold: m.Type == cardmsg.Hold, Online: online,
	}
	if online {
		r.Confirmation, _ = strings.CutPrefix(m.Confirmation, cardmsg.Confirmed)
	} else {
		r.Proof = *m.Chip
	}
	if m.PIN != "" {
		var err error
		if r.PIN, err = pinlock.Open(s.PINKey, m.PIN, m.Card); err != nil {
			return cardmsg.SecurityProblem, ""
		}
	}
	return s.Ledger.Charge(r)
}

func pinChecker(m cardmsg.Message) string {
	switch {
	case m.PIN != "":
		return "checked by bank"
	case m.Chip == nil || m.Chip.PINCheck == chip.NoPIN:
		return "not asked for"
	}
	return "checked by card"
}
