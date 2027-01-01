package tests

import (
	"path/filepath"
	"testing"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
)

// inTwo makes the payment processor ask first and collect later.
func (l *lab) inTwo(t *testing.T) (collect func()) {
	t.Helper()
	l.company.TwoMessages = true
	return func() {
		stop := make(chan struct{})
		go l.company.Collect(time.Hour, stop)
		t.Cleanup(func() { close(stop) })
	}
}

func (l *lab) balance(number string) int64 { return l.bank.Ledger.Balance(number) }

func TestACreditCardIsOnlyHeldUntilItIsCollected(t *testing.T) {
	l := start(t)
	collect := l.inTwo(t)
	if r := l.pay(t, "SALE00000001", goodCard, 20_00); r.Status != pos.Approved || r.Approval == "" {
		t.Fatalf("the sale ended with %+v", r)
	}
	if got := l.balance(goodCard); got != opening {
		t.Errorf("the bank already took the money: %d", got)
	}
	// What is held can't be spent twice.
	if r := l.pay(t, "SALE00000002", goodCard, opening-10_00); r.Code != cardmsg.InsufficientFunds {
		t.Errorf("held money was spent again: %+v", r)
	}
	// This is a debit card, so it pays with one message.
	if r := l.pay(t, "SALE00000003", bankCard, 5_00); r.Status != pos.Approved || l.balance(bankCard) != opening-5_00 {
		t.Errorf("the other card ended with %+v, and has %d", r, l.balance(bankCard))
	}
	l.expect(t, "money captured", collect)
	if got := l.balance(goodCard); got != opening-20_00 {
		t.Errorf("after collecting, the card has %d", got)
	}
}

func TestMoneyIsCollectedOnce(t *testing.T) {
	l := start(t)
	l.inTwo(t)
	const id = "SALE00000004"
	r := l.pay(t, id, goodCard, 20_00)
	for name, c := range map[string]struct {
		approval string
		cents    int64
	}{"another auth ID": {"000000", 20_00}, "another amount": {r.Approval, 21_00}} {
		if code := l.bank.Ledger.Collect("STORE001", id, c.approval, c.cents); code != cardmsg.InvalidSale {
			t.Errorf("%s got code %s", name, code)
		}
	}
	for range 2 {
		if code := l.bank.Ledger.Collect("STORE001", id, r.Approval, 20_00); code != cardmsg.Approved {
			t.Errorf("code %s", code)
		}
	}
	if got := l.balance(goodCard); got != opening-20_00 {
		t.Errorf("the card has %d", got)
	}
}

func TestACancelledHoldIsLetGo(t *testing.T) {
	l := start(t)
	l.inTwo(t)
	const id = "SALE00000005"
	r := l.pay(t, id, goodCard, 20_00)
	if refunded := l.bank.Ledger.Cancel("STORE001", id); refunded != 0 {
		t.Errorf("%d went back, but nothing had been taken", refunded)
	}
	if code := l.bank.Ledger.Collect("STORE001", id, r.Approval, 20_00); code != cardmsg.InvalidSale {
		t.Errorf("a cancelled sale was collected: %s", code)
	}
	if r := l.pay(t, "SALE00000006", goodCard, opening); r.Status != pos.Approved {
		t.Errorf("the money is still held: %+v", r)
	}
}

func TestARestartedPaymentProcessorStillCollects(t *testing.T) {
	l := start(t)
	l.used = filepath.Join(t.TempDir(), "used-sales.json")
	l.restartGateway(t)
	l.inTwo(t)
	l.pay(t, "SALE00000007", goodCard, 20_00)
	l.restartGateway(t)
	l.expect(t, "money captured", l.inTwo(t))
	if got := l.balance(goodCard); got != opening-20_00 {
		t.Errorf("the card has %d", got)
	}
}

func TestABankOnlyListensToAMemberThatSignedOn(t *testing.T) {
	for number, want := range map[string]pos.Status{"400001": pos.Approved, "400002": pos.Offline} {
		t.Run(number, func(t *testing.T) {
			l := start(t)
			addr := l.bankAddr
			l.stopBank()
			l.bank.Member = "400001"
			l.member = number
			l.startBank(t, addr)
			l.startGateway(t)
			l.checkout = l.newCheckout(t, t.TempDir())
			if r := l.pay(t, "SALE00000008", bankCard, 60_00); r.Status != want {
				t.Errorf("the sale ended with %+v", r)
			}
		})
	}
}

func TestABankHangsUpAQuietLine(t *testing.T) {
	l := start(t)
	addr := l.bankAddr
	l.stopBank()
	l.bank.HangUpAfter = timing.Idle / 2
	l.startBank(t, addr)
	l.expect(t, "line went quiet", func() {})
}
