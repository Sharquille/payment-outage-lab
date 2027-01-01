package tests

import (
	"testing"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
	"payment-outage-lab/pos"
)

func (l *lab) tap(t *testing.T, card string, cents int64) pos.Result {
	t.Helper()
	r, err := l.checkout.Tap(t.Context(), pos.NewSaleID(), l.insert(t, card), cents)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (l *lab) order(t *testing.T, card string, confirmed bool, cents int64) pos.Result {
	t.Helper()
	r, err := l.checkout.PayOnline(t.Context(), pos.NewSaleID(), l.insert(t, card), confirmed, cents)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestATapIsOnlyForSmallAmounts(t *testing.T) {
	l := start(t)
	if r := l.tap(t, goodCard, 5_00); r.Status != pos.Declined || r.Reason == "" {
		t.Errorf("a card terminal without taps took one: %+v", r)
	}
	l.checkout.Limits.Tap, l.bank.Ledger.TapLimit = 60_00, 50_00
	for _, card := range []string{goodCard, bankCard} { // also the one whose PIN only the bank knows
		if r := l.tap(t, card, 50_00); r.Status != pos.Approved {
			t.Errorf("a small tap ended with %+v", r)
		}
	}
	if r := l.tap(t, goodCard, 50_01); r.Code != cardmsg.NeedsCheck {
		t.Errorf("the bank took a tap that is too large: %+v", r)
	}
	if r := l.tap(t, goodCard, 60_01); r.Code != "" || r.Reason == "" {
		t.Errorf("the card terminal sent a tap that is too large: %+v", r)
	}
	if r := l.pay(t, "SALE00000001", goodCard, 60_01); r.Status != pos.Approved {
		t.Errorf("with a PIN, it ended with %+v", r)
	}
	l.wantBalance(t, opening-50_00-60_01)
}

// Nobody checked who holds a tapped card, and an order has no card at all. So the
// store doesn't take the risk while the bank is away.
func TestOnlyAnInsertedCardPaysOffline(t *testing.T) {
	l := start(t)
	l.checkout.Limits.Tap = 50_00
	l.stopBankBeforeCancel()
	card := l.insert(t, goodCard)
	l.checkout.GatewayURL = "https://127.0.0.1:1"
	for name, sell := range map[string]func() (pos.Result, error){
		"a tap": func() (pos.Result, error) { return l.checkout.Tap(t.Context(), pos.NewSaleID(), card, 5_00) },
		"an order": func() (pos.Result, error) {
			return l.checkout.PayOnline(t.Context(), pos.NewSaleID(), card, true, 5_00)
		},
	} {
		if r, err := sell(); err != nil || r.Status != pos.Offline || r.Reason == "" {
			t.Errorf("%s ended with %+v, %v", name, r, err)
		}
	}
	if waiting := l.checkout.Store.WaitingCents(); waiting != 0 {
		t.Errorf("%d cents are waiting to be sent", waiting)
	}
}

func TestALargeOrderNeedsTheCustomersYes(t *testing.T) {
	l := start(t)
	l.bank.Ledger.OnlineLimit = 30_00
	if r := l.order(t, goodCard, false, 30_00); r.Status != pos.Approved {
		t.Errorf("a small order ended with %+v", r)
	}
	if r := l.order(t, goodCard, false, 40_00); r.Code != cardmsg.NeedsCheck {
		t.Errorf("an order that nobody confirmed ended with %+v", r)
	}
	if r := l.order(t, goodCard, true, 40_00); r.Status != pos.Approved {
		t.Errorf("a confirmed order ended with %+v", r)
	}
	l.company.KeepProof = true
	if r := l.order(t, goodCard, true, 40_00); r.Code != cardmsg.NeedsCheck {
		t.Errorf("without its proof, the order ended with %+v", r)
	}
	l.wantBalance(t, opening-30_00-40_00)
}

func TestAConfirmationOnlyFitsItsOwnOrder(t *testing.T) {
	l := start(t)
	order := chip.Sale{ID: "SALE00000001", Terminal: "STORE001", Cents: 40_00}
	proof := l.insert(t, goodCard).Confirm(order)
	if !chip.Confirmed(testKey(1), order, proof) {
		t.Fatal("the bank doesn't know its own proof")
	}
	for name, change := range map[string]func(*chip.Sale){
		"another amount":   func(s *chip.Sale) { s.Cents++ },
		"another order":    func(s *chip.Sale) { s.ID = "SALE00000002" },
		"another terminal": func(s *chip.Sale) { s.Terminal = "STORE002" },
	} {
		other := order
		if change(&other); chip.Confirmed(testKey(1), other, proof) {
			t.Errorf("the proof also fits %s", name)
		}
	}
	if chip.Confirmed(testKey(2), order, proof) || chip.Confirmed(testKey(1), order, "") {
		t.Error("the proof fits another card, or none is needed")
	}
}

// The first digits decide it, and not the PIN: a tapped debit card has none.
func TestATappedDebitCardStillPaysWithOneMessage(t *testing.T) {
	l := start(t)
	l.inTwo(t)
	l.checkout.Limits.Tap = 50_00
	if r := l.tap(t, bankCard, 5_00); r.Status != pos.Approved || l.balance(bankCard) != opening-5_00 {
		t.Errorf("the tap ended with %+v, and the card has %d", r, l.balance(bankCard))
	}
}
