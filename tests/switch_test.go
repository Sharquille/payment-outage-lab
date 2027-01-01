package tests

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"payment-outage-lab/bank"
	"payment-outage-lab/cardmsg"
	"payment-outage-lab/cardswitch"
	"payment-outage-lab/chip"
	"payment-outage-lab/gateway"
	"payment-outage-lab/pos"
)

// throughSwitch puts a switch behind the payment processor, with a second bank
// that has the bank PIN card and its own PIN key.
func (l *lab) throughSwitch(t *testing.T) (harbour *bank.Server, stopHarbour func()) {
	t.Helper()
	harbour = &bank.Server{Log: l.logger("harbour"), PINKey: testKey(7), HangUpAfter: 30 * time.Second, Ledger: bank.NewLedger([]bank.Account{
		{Number: bankCard, PIN: pin, ChipKey: l.cards[bankCard].Key, Cents: opening},
	})}
	return harbour, l.newSwitch(t, l.bankAddr, harbour)
}

// newSwitch starts a switch that remembers nothing, and a payment processor and
// checkout that use it.
func (l *lab) newSwitch(t *testing.T, ourBank string, harbour *bank.Server) (stopHarbour func()) {
	t.Helper()
	listen := func() net.Listener {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { listener.Close() })
		return listener
	}
	theirs := listen()
	go harbour.Serve(theirs)

	// As in real life, the switch gives up before the payment processor does.
	impatient := timing
	impatient.Answer /= 2
	banks := map[string]*gateway.BankLine{}
	for name, addr := range map[string]string{cardswitch.OurBank: ourBank, cardswitch.HarbourBank: theirs.Addr().String()} {
		l.expect(t, "bank line up", func() { banks[name] = gateway.OpenBankLine(addr, impatient, l.logger("switch")) })
		t.Cleanup(banks[name].Close)
	}
	s := cardswitch.New("400001", []cardswitch.Route{{Digits: "4", Bank: cardswitch.OurBank}, {Digits: "5", Bank: cardswitch.HarbourBank}}, banks, l.logger("switch"))
	s.Keys = cardswitch.Keys{In: l.keys.BankPIN, Banks: map[string][]byte{cardswitch.OurBank: l.keys.BankPIN, cardswitch.HarbourBank: testKey(7)}}
	front := listen()
	go s.Serve(front)

	l.bankAddr = front.Addr().String()
	l.startGateway(t)
	l.checkout = l.newCheckout(t, t.TempDir())
	return func() { l.expect(t, "bank line lost", func() { theirs.Close() }) }
}

func (l *lab) payWith(t *testing.T, card *chip.Chip, cents int64) pos.Result {
	t.Helper()
	result, err := l.checkout.Pay(t.Context(), pos.NewSaleID(), card, pin, cents)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSwitchSendsEachCardToItsBank(t *testing.T) {
	l := start(t)
	harbour, stopHarbour := l.throughSwitch(t)
	ours, theirs := l.insert(t, goodCard), l.insert(t, bankCard)

	// The second sale also proves that the PIN was locked again for Harbour.
	for _, card := range []*chip.Chip{ours, theirs} {
		if r := l.payWith(t, card, 10_00); r.Status != pos.Approved || r.Approval == "" {
			t.Fatalf("not approved: %+v", r)
		}
	}
	balances := func(wantOurs, wantTheirs int64) {
		t.Helper()
		if a, b := l.bank.Ledger.Balance(goodCard), harbour.Ledger.Balance(bankCard); a != wantOurs || b != wantTheirs {
			t.Fatalf("balances %d and %d, want %d and %d", a, b, wantOurs, wantTheirs)
		}
	}
	balances(opening-10_00, opening-10_00)

	// The cancel has no card number, so the switch must remember the bank.
	harbour.LoseReplies.Store(1)
	if r := l.payWith(t, theirs, 20_00); r.Status != pos.Cancelled {
		t.Fatalf("a sale with no answer ended as %+v", r)
	}
	balances(opening-10_00, opening-10_00)

	// Only one bank's customers notice when that bank goes away.
	stopHarbour()
	if r := l.payWith(t, theirs, 5_00); r.Status != pos.Offline {
		t.Fatalf("sale without its bank: %+v", r)
	}
	if r := l.payWith(t, ours, 5_00); r.Status != pos.Approved {
		t.Fatalf("our own card was refused: %+v", r)
	}
	balances(opening-15_00, opening-10_00)
}

// A switch that restarted has forgotten which bank had the sale. The cancel
// must still reach it.
func TestCancelAfterTheSwitchForgot(t *testing.T) {
	l := start(t)
	ourBank := l.bankAddr
	harbour, _ := l.throughSwitch(t)
	id := pos.NewSaleID()
	if r, err := l.checkout.Pay(t.Context(), id, l.insert(t, bankCard), pin, 30_00); err != nil || r.Status != pos.Approved {
		t.Fatal(r, err)
	}
	l.newSwitch(t, ourBank, harbour)
	if r, err := l.checkout.Cancel(t.Context(), id); err != nil || r.Status != pos.Cancelled {
		t.Fatal(r, err)
	}
	if got := harbour.Ledger.Balance(bankCard); got != opening {
		t.Fatalf("balance %d after the cancel, want %d", got, opening)
	}
}

// Two banks don't know each other's sale IDs, so the switch must refuse to use
// one twice. Otherwise both take money, and a cancel only reaches one.
func TestOneSaleIDCannotChargeTwoBanks(t *testing.T) {
	l := start(t)
	harbour, _ := l.throughSwitch(t)
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 10_00), pos.Approved)
	l.restartGateway(t) // it no longer knows the ID
	l.forget(t)
	if r, err := l.checkout.Pay(t.Context(), id, l.insert(t, bankCard), pin, 10_00); err == nil {
		t.Errorf("the second card got %+v", r)
	}
	if ours, theirs := l.bank.Ledger.Balance(goodCard), harbour.Ledger.Balance(bankCard); ours != opening-10_00 || theirs != opening {
		t.Errorf("balances %d and %d, want only the first bank charged", ours, theirs)
	}
}

// The payment processor and the switch both restart. Only the file of used sale IDs
// still knows that the first bank has had this one.
func TestOneSaleIDCannotChargeTwoBanksAfterEverythingRestarts(t *testing.T) {
	l := start(t)
	ourBank := l.bankAddr
	l.used = filepath.Join(t.TempDir(), "data", "used-sales.json")
	harbour, _ := l.throughSwitch(t)
	id := pos.NewSaleID()
	first := l.pay(t, id, goodCard, 10_00)
	wantStatus(t, first, pos.Approved)

	l.newSwitch(t, ourBank, harbour) // and a new payment processor
	if r, err := l.checkout.Pay(t.Context(), id, l.insert(t, bankCard), pin, 10_00); err == nil {
		t.Errorf("the second card got %+v", r)
	}
	if ours, theirs := l.bank.Ledger.Balance(goodCard), harbour.Ledger.Balance(bankCard); ours != opening-10_00 || theirs != opening {
		t.Errorf("balances %d and %d, want only the first bank charged", ours, theirs)
	}
	if again := l.pay(t, id, goodCard, 10_00); again != first {
		t.Errorf("the first card's repeat = %+v, want %+v", again, first)
	}
	l.wantBalance(t, opening-10_00)
	text, err := os.ReadFile(l.used)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), id) || strings.Contains(string(text), goodCard) || strings.Contains(string(text), goodCard[12:]+`"`) {
		t.Errorf("the file should have the sale ID and no card number: %s", text)
	}
}

// Work for one bank must not wait until another bank is back.
func TestOneBankAwayDoesNotHoldUpTheOther(t *testing.T) {
	l := start(t)
	harbour, _ := l.throughSwitch(t)
	l.stopBank()
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 5_00), pos.Saved) // first in the queue

	refund := pos.NewSaleID()
	wantStatus(t, l.pay(t, refund, bankCard, 30_00), pos.Approved)
	gone, stop := context.WithCancel(t.Context())
	stop()
	if r, err := l.checkout.Cancel(gone, refund); err != nil || r.Status != pos.Unknown {
		t.Fatal(r, err)
	}

	done, err := l.checkout.SendSaved(t.Context())
	if err != nil || len(done) != 1 || done[0].ID != refund || done[0].Result.Status != pos.Cancelled {
		t.Errorf("finished %+v, %v, want only the refund", done, err)
	}
	if got := harbour.Ledger.Balance(bankCard); got != opening {
		t.Errorf("balance %d after the refund, want %d", got, opening)
	}
}

// Field 90 must name the message that the receiver saw. The switch gives every
// message a new STAN, so it has to translate.
func TestCancelNamesTheSaleItUndoes(t *testing.T) {
	for name, through := range map[string]bool{"straight to the bank": false, "through a switch": true} {
		t.Run(name, func(t *testing.T) {
			l := start(t)
			if through {
				l.throughSwitch(t)
			}
			for range 3 { // sales for the other bank, so the two lines' STANs drift apart
				l.pay(t, pos.NewSaleID(), bankCard, 1_00)
			}
			id := pos.NewSaleID()
			wantStatus(t, l.pay(t, id, goodCard, 20_00), pos.Approved)
			if r, err := l.checkout.Cancel(t.Context(), id); err != nil || r.Status != pos.Cancelled {
				t.Fatal(r, err)
			}
			sale, cancel := map[string]any{}, map[string]any{}
			for line := range strings.Lines(l.logs.String()) {
				if !strings.Contains(line, `"part":"bank","sale":"`+id+`"`) {
					continue
				}
				into := &sale
				if strings.Contains(line, `"msg":"reversal confirmed"`) {
					into = &cancel
				}
				if err := json.Unmarshal([]byte(line), into); err != nil {
					t.Fatal(err)
				}
			}
			if sale["trace"] == nil || cancel["original_trace"] != sale["trace"] || cancel["trace"] == sale["trace"] {
				t.Errorf("the cancel names trace %v, and the sale had %v", cancel["original_trace"], sale["trace"])
			}
		})
	}
}

// The books only match if a cancel says how much it gives back, whoever restarted.
func TestCancelKeepsItsAmountAfterARestart(t *testing.T) {
	for name, through := range map[string]bool{"the checkout knows it": false, "the switch knows it": true} {
		t.Run(name, func(t *testing.T) {
			l, line := start(t), &tap{}
			l.bankAddr = line.start(t, l.bankAddr)
			if through {
				l.throughSwitch(t)
			}
			l.restartGateway(t)
			id := pos.NewSaleID()
			wantStatus(t, l.pay(t, id, goodCard, 12_50), pos.Approved)
			l.restartGateway(t)
			if through {
				l.forget(t)
			}
			line.take()
			if r, err := l.checkout.Cancel(t.Context(), id); err != nil || r.Status != pos.Cancelled {
				t.Fatal(r, err)
			}
			if m := findMessage(t, line.take(), cardmsg.Cancel); m.Amount != 12_50 {
				t.Errorf("the bank was told to give back %d cents, want 1250", m.Amount)
			}
		})
	}
}

// Who, what, when, where, and whether it worked: what PCI DSS 10.2.2 asks of a
// security log, with a terminal in place of a person.
func TestEveryAnswerInTheLogsIsComplete(t *testing.T) {
	l := start(t)
	id := pos.NewSaleID()
	r := l.pay(t, id, goodCard, 20_00)
	found := 0
	for line := range strings.Lines(l.logs.String()) {
		e := map[string]any{}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e["sale"] != id || e["code"] == nil {
			continue
		}
		found++
		if e["time"] == nil || e["msg"] == nil || e["part"] == nil || e["terminal"] != "STORE001" || e["code"] != "00" || e["approval"] != r.Approval {
			t.Errorf("something is missing: %s", line)
		}
	}
	if found != 3 {
		t.Errorf("%d programs wrote the answer down, want 3", found)
	}
}
