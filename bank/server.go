package bank

import (
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/moov-io/iso8583"
	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pinlock"
)

// Settings is what the bank reads when it starts.
type Settings struct {
	PINKey   []byte    `json:"pin_key"` // shared with the payment company
	Accounts []Account `json:"accounts"`
}

// quietLimit is how long the bank keeps a line that has gone silent. The
// payment company checks its line far more often than this.
const quietLimit = 30 * time.Second

// Server answers ISO 8583 messages. Lines stay open, and carry many sales.
type Server struct {
	Ledger *Ledger
	PINKey []byte
	Log    *slog.Logger
	// LoseReplies makes the bank do the work but stay silent for this many
	// sales, to imitate a line that fails before the answer gets back.
	LoseReplies atomic.Int64
}

// Serve accepts lines until the listener is closed, then hangs them all up.
func (s *Server) Serve(l net.Listener) error {
	return cardmsg.Serve(l, quietLimit, s.Log, s.handle)
}

func (s *Server) handle(conn *connection.Connection, iso *iso8583.Message) {
	m, err := cardmsg.Unpack(iso)
	if err != nil {
		s.Log.Warn("unreadable message", "error", err.Error())
		return
	}
	log := s.Log.With("sale", m.SaleID, "terminal", m.Terminal)
	request := m
	m.Card, m.PIN, m.Chip, m.Entry, m.ShopKind, m.Shop = "", "", nil, "", "", "" // the reply doesn't need them

	switch m.Type {
	case cardmsg.LineCheck:
		m.Type, m.Code = cardmsg.LineCheckReply, cardmsg.Approved
	case cardmsg.Sale, cardmsg.SavedSale:
		m.Type = cardmsg.SaleReply
		if request.Type == cardmsg.SavedSale {
			m.Type = cardmsg.SavedSaleReply
		}
		m.Code, m.Approval = s.charge(request)
		log.Info("sale answered", "code", m.Code, "approval", m.Approval, "trace", m.Trace, "cents", m.Amount, "balance", s.Ledger.Balance(request.Card),
			"pin", pinChecker(request), "saved", request.Type == cardmsg.SavedSale)
		if s.LoseReplies.Add(-1) >= 0 {
			log.Warn("reply lost")
			return
		}
	case cardmsg.Cancel:
		m.Type, m.Code = cardmsg.CancelReply, cardmsg.Approved
		log.Info("cancel confirmed", "refunded", s.Ledger.Cancel(m.Terminal, m.SaleID),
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
	if m.Chip == nil {
		return cardmsg.SecurityProblem, ""
	}
	r := Request{
		Terminal: m.Terminal, ID: m.SaleID, Card: m.Card, Cents: m.Amount, ShopKind: m.ShopKind,
		Proof: *m.Chip, Saved: m.Type == cardmsg.SavedSale,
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
	if m.PIN != "" {
		return "checked by bank"
	}
	return "checked by card"
}
