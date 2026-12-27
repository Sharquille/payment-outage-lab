package gateway

import (
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/moov-io/iso8583"
	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/cardmsg"
)

// In v0.9.4 the library can lock up when a line fails at the same moment as a
// send times out. This makes the two meet, again and again. Every sale must
// still get an answer, and the line must still come back.
func TestLineFailingAsSalesTimeOut(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	const wait = 5 * time.Millisecond
	lines := make(chan net.Conn)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			// This bank answers "are you there?" and nothing else.
			cardmsg.Answer(conn, connection.InboundMessageHandler(func(c *connection.Connection, iso *iso8583.Message) {
				if m, _ := cardmsg.Unpack(iso); m.Type == cardmsg.LineCheck {
					m.Type = cardmsg.LineCheckReply
					reply, _ := cardmsg.Pack(m)
					c.Reply(reply)
				}
			}))
			lines <- conn
		}
	}()
	b := OpenBankLine(listener.Addr().String(), Timing{Answer: wait, Check: time.Second, Idle: time.Minute, Retry: time.Millisecond},
		slog.New(slog.DiscardHandler))
	defer b.Close()

	for round := range 100 {
		var conn net.Conn
		select {
		case conn = <-lines:
		case <-time.After(3 * time.Second):
			t.Fatalf("round %d: the line never came back", round)
		}
		for ready := false; !ready; time.Sleep(100 * time.Microsecond) {
			b.mu.Lock()
			ready = b.conn != nil
			b.mu.Unlock()
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			var wg sync.WaitGroup
			for range 20 {
				wg.Go(func() {
					if _, err := b.Send(&cardmsg.Message{Type: cardmsg.Cancel, SaleID: "TESTSALE0001", Terminal: "STORE001"}); err == nil {
						t.Error("got an answer from a silent bank")
					}
				})
			}
			wg.Wait()
		}()
		time.AfterFunc(wait, func() { conn.Close() })
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("round %d: a sale was left hanging", round)
		}
	}
}
