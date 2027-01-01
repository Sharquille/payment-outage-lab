package gateway

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/moov-io/iso8583"
	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/cardmsg"
)

// ErrNotSent means the bank cannot have seen the message.
var ErrNotSent = errors.New("message never reached the bank")

// Timing sets how patient a BankLine is, and who it says it is.
type Timing struct {
	Answer time.Duration // wait for the bank to answer a sale or cancel
	Check  time.Duration // wait for the bank to answer "are you there?"
	Idle   time.Duration // quiet time before asking that
	Retry  time.Duration // pause between attempts to reconnect
	// Member is our number at the bank, if it wants us to sign on.
	Member string
}

// BankLine keeps one line to the bank open and opens it again when it fails.
// While the line is down, sales are turned away at once instead of waiting.
type BankLine struct {
	addr    string
	timing  Timing
	options []connection.Option
	log     *slog.Logger
	trace   atomic.Uint32
	stop    chan struct{}

	mu   sync.Mutex
	conn *connection.Connection // nil while the line is down
}

// OpenBankLine starts connecting in the background, and carries on until Close.
// The line is encrypted if options say how to check the bank's certificate.
func OpenBankLine(addr string, timing Timing, log *slog.Logger, options ...connection.Option) *BankLine {
	b := &BankLine{addr: addr, timing: timing, log: log, options: options, stop: make(chan struct{})}
	go b.keepOpen()
	return b
}

// Close gives up the line for good.
func (b *BankLine) Close() { close(b.stop) }

// keepOpen does the job of the library's Pool. The Pool only reconnects after a
// failed connection has closed, and in v0.9.4 that never happens if the line
// fails at the same moment as a send times out. The failure itself is always
// reported, so this goes by that.
func (b *BankLine) keepOpen() {
	reported := ""
	for {
		failed := make(chan error, 1)
		conn, err := b.connect(failed)
		if err == nil {
			b.log.Info("bank line up", "bank", b.addr)
			reported = ""
			b.use(conn)
			select {
			case err = <-failed:
				b.use(nil)
				b.log.Warn("bank line lost", "error", err.Error())
			case <-b.stop:
				b.use(nil)
				conn.TriggerFailure(errors.New("payment processor stopped"))
				return
			}
		} else if err.Error() != reported { // once per reason, not once per try
			reported = err.Error()
			b.log.Warn("bank line down", "error", reported)
		}
		select {
		case <-time.After(b.timing.Retry):
		case <-b.stop:
			return
		}
	}
}

func (b *BankLine) connect(failed chan<- error) (*connection.Connection, error) {
	conn, err := cardmsg.Dialer(b.addr, append(slices.Clone(b.options),
		connection.ConnectTimeout(b.timing.Check),
		connection.IdleTime(b.timing.Idle),
		// Longer than ask ever waits, so the library's own timeout stays out of
		// the way of a failing line.
		connection.SendTimeout(b.timing.Answer+b.timing.Check+time.Minute),
		connection.PingHandler(func(c *connection.Connection) { b.check(c) }),
		connection.WithConnectionFailedHandler(func(_ *connection.Connection, err error) { failed <- err }),
	)...)
	if err != nil {
		return nil, err
	}
	if err := conn.Connect(); err != nil {
		return nil, err
	}
	// A bank that has hung still accepts the connection. It only counts as up
	// once it answers.
	if err := b.check(conn); err != nil {
		return nil, err
	}
	if b.timing.Member != "" {
		b.signOn(conn)
	}
	return conn, nil
}

func (b *BankLine) use(conn *connection.Connection) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.conn = conn
}

func (b *BankLine) Up() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.conn != nil
}

// Send asks the bank and waits for the matching answer. It puts a new time and
// trace number in m, unless the line is down.
func (b *BankLine) Send(m *cardmsg.Message) (cardmsg.Message, error) {
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	if conn == nil {
		return cardmsg.Message{}, ErrNotSent
	}
	reply, err := b.ask(conn, m, b.timing.Answer)
	if errors.Is(err, connection.ErrSendTimeout) {
		go b.check(conn) // one slow answer, or a dead line?
	}
	if err != nil {
		return cardmsg.Message{}, err
	}
	want := map[string]string{
		cardmsg.Sale: cardmsg.SaleReply, cardmsg.Hold: cardmsg.HoldReply, cardmsg.SavedSale: cardmsg.SavedSaleReply, cardmsg.Cancel: cardmsg.CancelReply,
	}[m.Type]
	if reply.Type != want || reply.SaleID != m.SaleID || reply.Terminal != m.Terminal {
		return cardmsg.Message{}, errors.New("reply does not match the request")
	}
	return reply, nil
}

// check drops the line if the bank doesn't answer "are you there?".
func (b *BankLine) check(conn *connection.Connection) error {
	_, err := b.ask(conn, &cardmsg.Message{Type: cardmsg.LineCheck, LineCheck: cardmsg.EchoTest}, b.timing.Check)
	if err != nil {
		err = fmt.Errorf("echo test: %w", err)
		conn.TriggerFailure(err)
	}
	return err
}

// signOn tells the bank who we are. A refusal is only written down: the line stays
// open, as with many real payment processors, and every sale on it is turned away.
func (b *BankLine) signOn(conn *connection.Connection) {
	reply, err := b.ask(conn, &cardmsg.Message{Type: cardmsg.LineCheck, LineCheck: cardmsg.SignOn, Acquirer: b.timing.Member}, b.timing.Check)
	switch {
	case err != nil:
		b.log.Warn("no answer to our sign-on", "error", err.Error())
	case reply.Code != cardmsg.Approved:
		b.log.Warn("the bank refused our sign-on", "code", reply.Code, "member", b.timing.Member)
	default:
		b.log.Info("signed on at the bank", "member", b.timing.Member)
	}
}

// ask keeps its own time, so nothing that goes wrong inside the library can
// leave a customer waiting.
func (b *BankLine) ask(conn *connection.Connection, m *cardmsg.Message, wait time.Duration) (cardmsg.Message, error) {
	m.SentAt = time.Now().UTC().Format("0102150405")
	m.Trace = fmt.Sprintf("%06d", b.trace.Add(1)%1_000_000) // the library matches answers by this
	iso, err := cardmsg.Pack(*m)
	if err != nil {
		return cardmsg.Message{}, err
	}
	type answer struct {
		iso *iso8583.Message
		err error
	}
	answers := make(chan answer, 1)
	go func() {
		reply, err := conn.Send(iso)
		answers <- answer{reply, err}
	}()
	select {
	case a := <-answers:
		if a.err != nil {
			return cardmsg.Message{}, a.err
		}
		return cardmsg.Unpack(a.iso)
	case <-time.After(wait):
		return cardmsg.Message{}, connection.ErrSendTimeout
	}
}
