package tests

import (
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"payment-outage-lab/pos"
)

func TestManySalesShareOneBankLine(t *testing.T) {
	t.Parallel()
	l := start(t)
	var wg sync.WaitGroup
	for range 20 {
		checkout, card := l.newCheckout(t, t.TempDir()), l.newCard(t, goodCard)
		wg.Go(func() {
			for range 5 {
				got, err := checkout.Pay(t.Context(), pos.NewSaleID(), card, pin, 100)
				if err != nil || got.Status != pos.Approved {
					t.Errorf("got %+v, %v", got, err)
				}
			}
		})
	}
	wg.Wait()
	l.wantBalance(t, opening-100_00)
	if n := strings.Count(l.logs.String(), "line opened"); n != 1 {
		t.Errorf("%d lines opened to the bank, want 1", n)
	}
}

// freezer passes traffic on until it is frozen. Then it swallows everything
// without closing the line, like a cable cut far away.
type freezer struct{ frozen atomic.Bool }

func (f *freezer) start(t *testing.T, addr string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	pass := func(to, from net.Conn) {
		defer to.Close()
		buf := make([]byte, 4096)
		for {
			n, err := from.Read(buf)
			if err != nil {
				return
			}
			if !f.frozen.Load() {
				to.Write(buf[:n])
			}
		}
	}
	go func() {
		for {
			in, err := listener.Accept()
			if err != nil {
				return
			}
			if f.frozen.Load() {
				go io.Copy(io.Discard, in)
				continue
			}
			out, err := net.Dial("tcp", addr)
			if err != nil {
				in.Close()
				continue
			}
			go pass(out, in)
			go pass(in, out)
		}
	}()
	return listener.Addr().String()
}

func TestSilentBankLineIsNoticedAndReopened(t *testing.T) {
	t.Parallel()
	l := start(t)
	f := &freezer{}
	l.bankAddr = f.start(t, l.bankAddr)
	l.restartGateway(t)
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 1000), pos.Approved)

	// Nobody is paying, and still the dead line is found.
	l.expect(t, "bank line lost", func() { f.frozen.Store(true) })
	// So the next customer isn't kept waiting. A sale sent down the dead line
	// would come back as unknown.
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 1000), pos.Saved)
	l.expect(t, "bank line up", func() { f.frozen.Store(false) })
	l.wantDone(t, id+" approved")
	l.wantBalance(t, opening-2000) // the first sale and the saved one
}
