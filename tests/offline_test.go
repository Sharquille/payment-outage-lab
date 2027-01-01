package tests

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"payment-outage-lab/bank"
	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
	"payment-outage-lab/pos"
)

func wantRefused(t *testing.T, got pos.Result, reason string) {
	t.Helper()
	if got.Status != pos.Offline || got.Reason != reason {
		t.Errorf("got %+v, want offline with %q", got, reason)
	}
}

func (l *lab) wantWaiting(t *testing.T, want ...string) {
	t.Helper()
	var got []string
	for _, e := range l.checkout.Store.List() {
		got = append(got, e.ID+" "+e.State)
	}
	if len(got) != len(want) {
		t.Fatalf("waiting = %q, want %q", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("waiting = %q, want %q", got, want)
		}
	}
}

func TestOfflineSalesSurviveARestartAndAreChargedOnce(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.gateway.Close()
	a, b := pos.NewSaleID(), pos.NewSaleID()
	wantStatus(t, l.pay(t, a, goodCard, 1000), pos.Saved)
	wantStatus(t, l.pay(t, b, goodCard, 1500), pos.Saved)
	l.wantBalance(t, opening)

	l.restartCheckout(t)
	l.wantWaiting(t, a+" "+pos.ToSend, b+" "+pos.ToSend)
	l.wantDone(t) // still no line
	l.wantWaiting(t, a+" "+pos.ToSend, b+" "+pos.ToSend)

	l.restartGateway(t)
	l.wantDone(t, a+" approved", b+" approved")
	l.wantDone(t)
	l.restartCheckout(t)
	l.wantWaiting(t)
	l.wantBalance(t, opening-2500)
}

// The payment processor answers but can't reach the bank.
func TestBankDownIsSoldOffline(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.stopBank()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Saved)
	l.wantDone(t)
	l.startBank(t, l.bankAddr)
	l.wantDone(t, id+" approved")
	l.wantBalance(t, opening-2000)
}

func TestCardThatNeedsTheBankIsRefusedOffline(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.gateway.Close()
	wantRefused(t, l.pay(t, pos.NewSaleID(), bankCard, 1000), "only the bank can check this card's PIN")
	if got := l.payWithPIN(t, pos.NewSaleID(), goodCard, "000000", 1000); got.Status != pos.Declined {
		t.Errorf("wrong PIN offline: got %+v, want declined", got)
	}
	l.wantWaiting(t)
}

func TestStoreLimits(t *testing.T) {
	t.Parallel()
	l := start(t) // 50.00 for one sale, 60.00 waiting
	l.gateway.Close()
	wantRefused(t, l.pay(t, pos.NewSaleID(), goodCard, 50_01), "too large to sell offline")
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 50_00), pos.Saved)
	wantRefused(t, l.pay(t, pos.NewSaleID(), goodCard, 10_01), "too much money is already waiting to be sent")
	l.restartCheckout(t) // the total must not start again
	wantRefused(t, l.pay(t, pos.NewSaleID(), goodCard, 10_01), "too much money is already waiting to be sent")
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 10_00), pos.Saved)

	l.restartGateway(t)
	if _, err := l.checkout.SendSaved(t.Context()); err != nil {
		t.Fatal(err)
	}
	l.wantBalance(t, opening-60_00)
	l.gateway.Close()
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 20_00), pos.Saved) // room again
}

func TestCardLimits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		cents   int64
		allowed int
	}{
		"number of sales": {1, chip.MaxOfflineSales},
		"amount":          {30_00, chip.MaxOfflineCents / 30_00},
	} {
		t.Run(name, func(t *testing.T) {
			l := start(t)
			l.checkout.Limits.Waiting = 1000_00
			url := l.checkout.GatewayURL
			l.checkout.GatewayURL = "https://127.0.0.1:1" // nothing listens here
			for range c.allowed {
				wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, c.cents), pos.Saved)
			}
			wantRefused(t, l.pay(t, pos.NewSaleID(), goodCard, c.cents), "card has reached its offline limit")

			l.checkout.GatewayURL = url
			wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, c.cents), pos.Approved)
			l.checkout.GatewayURL = "https://127.0.0.1:1"
			wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, c.cents), pos.Saved)
		})
	}
}

func TestLostAnswerToASavedSaleChargesOnce(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.stopBank()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Saved)
	l.startBank(t, l.bankAddr)
	l.bank.LoseReplies.Store(1)
	l.wantDone(t)
	l.wantBalance(t, opening-2000) // charged, but the checkout doesn't know
	l.wantWaiting(t, id+" "+pos.ToSend)
	l.restartGateway(t) // and the payment processor forgets too
	l.wantDone(t, id+" approved")
	l.wantBalance(t, opening-2000)
}

// The store carries this risk, so the loss must stay on record.
func TestSavedSaleTheBankTurnsDownIsKeptAsNotPaid(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.stopBank()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, emptyCard, 2000), pos.Saved)
	l.startBank(t, l.bankAddr)
	l.wantDone(t, id+" declined")
	l.restartCheckout(t)
	l.wantWaiting(t, id+" "+pos.NotPaid)
	if e := l.checkout.Store.List()[0]; e.Code != cardmsg.InsufficientFunds || e.Cents != 2000 || e.Last4 != "0002" {
		t.Errorf("record = %+v", e)
	}
	l.wantDone(t)
}

// New keys at the payment processor must not stop a store from selling offline for
// good. If the old key comes back, the sale is still there.
func TestSavedSaleThatCannotBeOpenedDoesNotBlockTheStore(t *testing.T) {
	t.Parallel()
	l := start(t) // 60.00 may wait
	l.gateway.Close()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 50_00), pos.Saved)

	oldKey := l.keys.Open
	other, err := pos.SealingKey.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if l.keys.Open, err = other.Bytes(); err != nil {
		t.Fatal(err)
	}
	l.restartGateway(t)
	l.wantDone(t)
	l.wantWaiting(t, id+" "+pos.Stuck)
	if waiting := l.checkout.Store.WaitingCents(); waiting != 0 {
		t.Errorf("%d cents still use up the limit", waiting)
	}

	l.gateway.Close()
	next := pos.NewSaleID()
	wantStatus(t, l.pay(t, next, goodCard, 40_00), pos.Saved)
	l.keys.Open = oldKey
	l.restartGateway(t)
	l.restartCheckout(t)
	l.wantDone(t, id+" approved", next+" approved")
	l.wantBalance(t, opening-90_00)
}

// The payment processor saw this sale with its new key, but never sent it. When the
// old key comes back, its record from then must not get in the way.
func TestSaleThatWasNeverSentIsNotAUsedID(t *testing.T) {
	t.Parallel()
	l := start(t)
	oldKey := l.keys.Open
	other, err := pos.SealingKey.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if l.keys.Open, err = other.Bytes(); err != nil {
		t.Fatal(err)
	}
	l.used = filepath.Join(t.TempDir(), "used-sales.json")
	l.restartGateway(t)
	l.stopBank()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 20_00), pos.Saved)

	l.startBank(t, l.bankAddr)
	l.wantDone(t)
	l.wantWaiting(t, id+" "+pos.Stuck)
	l.keys.Open = oldKey
	l.restartGateway(t)
	l.wantDone(t, id+" approved")
	l.wantBalance(t, opening-20_00)
}

// A customer's refund must go out, even if the record of an older sale can't be
// written.
func TestFullDiskAtTheStoreDoesNotHoldUpARefund(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.gateway.Close()
	saved, refund := pos.NewSaleID(), pos.NewSaleID()
	wantStatus(t, l.pay(t, saved, goodCard, 20_00), pos.Saved)
	if r, err := l.checkout.Cancel(t.Context(), refund); err != nil || r.Status != pos.Unknown {
		t.Fatal(r, err)
	}
	other, err := pos.SealingKey.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if l.keys.Open, err = other.Bytes(); err != nil {
		t.Fatal(err)
	}
	l.restartGateway(t)
	folder := filepath.Join(l.dir, "STORE001")
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o700) })
	l.expect(t, "reversal confirmed", func() {
		if _, err := l.checkout.SendSaved(t.Context()); err == nil {
			t.Error("nobody heard that the disk is full")
		}
	})
}

// The disk is copied while the bank is being asked, which is what a power cut
// at that moment would leave behind.
func TestCrashDuringASaleIsCancelledAfterRestart(t *testing.T) {
	t.Parallel()
	l := start(t)
	crashed := t.TempDir()
	next := l.checkout.HTTP.Transport
	l.checkout.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if err := os.CopyFS(filepath.Join(crashed, "copy"), os.DirFS(l.dir)); err != nil {
			t.Error(err)
		}
		return next.RoundTrip(r)
	})
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Approved)
	l.wantBalance(t, opening-2000)

	l.checkout.HTTP.Transport = next
	l.checkout = l.newCheckout(t, filepath.Join(crashed, "copy"))
	l.wantWaiting(t, id+" "+pos.Asked)
	l.wantDone(t, id+" cancelled")
	l.wantBalance(t, opening)
	l.wantWaiting(t)
}

// The line fails during one sale. The next customer can still pay, and both
// sales are put right when the line returns.
func TestLineCutDuringASale(t *testing.T) {
	t.Parallel()
	l := start(t)
	var cut atomic.Bool
	next := l.checkout.HTTP.Transport
	l.checkout.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if cut.Load() {
			return nil, io.ErrClosedPipe
		}
		resp, err := next.RoundTrip(r)
		if err == nil {
			resp.Body.Close()
		}
		cut.Store(true)
		return nil, io.ErrUnexpectedEOF
	})
	first, second := pos.NewSaleID(), pos.NewSaleID()
	wantStatus(t, l.pay(t, first, goodCard, 2000), pos.Unknown)
	wantStatus(t, l.pay(t, second, goodCard, 2000), pos.Saved)
	l.wantBalance(t, opening-2000) // the first sale, charged without anyone knowing
	l.wantWaiting(t, first+" "+pos.ToCancel, second+" "+pos.ToSend)
	l.checkout.HTTP.Transport = next
	l.wantDone(t, first+" cancelled", second+" approved")
	l.wantBalance(t, opening-2000)
}

func TestSavedSaleCanBeCancelledBeforeItIsSent(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.stopBank()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Saved)
	got, err := l.checkout.Cancel(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, got, pos.Unknown)
	l.wantWaiting(t, id+" "+pos.ToCancel)
	l.startBank(t, l.bankAddr)
	l.wantDone(t, id+" cancelled")
	l.wantBalance(t, opening)
}

func TestStoppingTheCheckoutDoesNotSellOffline(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.gateway.Close()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	got, err := l.checkout.Pay(ctx, pos.NewSaleID(), l.insert(t, goodCard), pin, 2000)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, got, pos.Unknown)
}

func TestSaleAlreadyWaitingCannotBeReplaced(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.gateway.Close()
	id := pos.NewSaleID()
	l.pay(t, id, goodCard, 1000)
	if got, err := l.checkout.Pay(t.Context(), id, l.insert(t, goodCard), pin, 1); err == nil {
		t.Errorf("got %+v, want an error", got)
	}
	if e := l.checkout.Store.List(); len(e) != 1 || e[0].Cents != 1000 {
		t.Errorf("waiting = %+v, want the first sale untouched", e)
	}
}

func TestOneCheckoutPerFolder(t *testing.T) {
	t.Parallel()
	l := start(t)
	if _, err := pos.OpenStore(filepath.Join(l.dir, "STORE001")); err == nil {
		t.Error("two checkouts opened the same folder")
	}
}

// Every change to a signed sale must be refused, and must not spoil the real one.
func TestForgedSalesAreRefused(t *testing.T) {
	t.Parallel()
	l := start(t)
	card := l.insert(t, goodCard)
	sale := chip.Sale{ID: "REALSALE0001", Terminal: "STORE001", Cents: 2000}
	online, err := card.Start(sale, pin)
	if err != nil {
		t.Fatal(err)
	}
	offline, err := card.ApproveOffline(sale)
	if err != nil {
		t.Fatal(err)
	}
	real := bank.Request{Terminal: "STORE001", ID: sale.ID, Card: goodCard, Cents: 2000, Proof: offline, Saved: true}
	for name, change := range map[string]func(*bank.Request){
		"amount":                   func(r *bank.Request) { r.Cents = 9900 },
		"used for another sale":    func(r *bank.Request) { r.ID = "OTHERSALE001" },
		"another store":            func(r *bank.Request) { r.Terminal = "STORE002" },
		"another card":             func(r *bank.Request) { r.Card = bankCard },
		"bank skipped":             func(r *bank.Request) { r.Proof = online },
		"decision rewritten":       func(r *bank.Request) { r.Proof = online; r.Proof.Decision = chip.ApprovedOffline },
		"counter turned back":      func(r *bank.Request) { r.Proof.Counter = "0000" },
		"signed amount rewritten":  func(r *bank.Request) { r.Proof.Amount = "000000009900" },
		"no proof":                 func(r *bank.Request) { r.Proof = chip.Proof{} },
		"offline proof, sent live": func(r *bank.Request) { r.Saved = false },
	} {
		forged := real
		change(&forged)
		if code, _ := l.bank.Ledger.Charge(forged); code != cardmsg.SecurityProblem {
			t.Errorf("%s: code = %q, want %q", name, code, cardmsg.SecurityProblem)
		}
	}
	l.wantBalance(t, opening)
	if code, _ := l.bank.Ledger.Charge(real); code != cardmsg.Approved {
		t.Errorf("real sale: code = %q, want %q", code, cardmsg.Approved)
	}
	l.wantBalance(t, opening-2000)
}

// A bank-PIN card can't be used by leaving the PIN out.
func TestMissingPINIsRefused(t *testing.T) {
	t.Parallel()
	l := start(t)
	sale := chip.Sale{ID: "NOPIN0000001", Terminal: "STORE001", Cents: 2000}
	proof, err := l.insert(t, bankCard).Start(sale, "")
	if err != nil {
		t.Fatal(err)
	}
	code, _ := l.bank.Ledger.Charge(bank.Request{Terminal: sale.Terminal, ID: sale.ID, Card: bankCard, Cents: 2000, Proof: proof})
	if code != cardmsg.WrongPIN {
		t.Errorf("code = %q, want %q", code, cardmsg.WrongPIN)
	}
}
