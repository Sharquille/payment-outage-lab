package bank

import (
	"fmt"
	"path/filepath"
	"testing"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
)

// A bank that forgot a sale could charge it twice, so a full one refuses new
// sales and still knows the old ones.
func TestAFullBankRefusesNewSales(t *testing.T) {
	const number, pin = "4111111111111111", "1234"
	key := []byte("0123456789abcdef")
	card, err := chip.Insert(chip.Card{Name: "test", Number: number, PIN: pin, Key: key}, filepath.Join(t.TempDir(), "card.json"))
	if err != nil {
		t.Fatal(err)
	}
	l := NewLedger([]Account{{Number: number, Cents: 1000, PIN: pin, ChipKey: key}})
	charge := func(id string) string {
		proof, err := card.Start(chip.Sale{ID: id, Terminal: "STORE001", Cents: 100}, pin)
		if err != nil {
			t.Fatal(err)
		}
		code, _ := l.Charge(Request{Terminal: "STORE001", ID: id, Card: number, Cents: 100, Proof: proof})
		return code
	}
	if code := charge("OLD"); code != cardmsg.Approved {
		t.Fatalf("the first sale got code %s", code)
	}
	for i := range maxSales + 5 {
		l.Cancel("STORE001", fmt.Sprint(i))
	}
	if code := charge("NEW"); code != cardmsg.BankUnavailable {
		t.Errorf("a new sale got code %s", code)
	}
	if code := charge("OLD"); code != cardmsg.Approved || l.Balance(number) != 900 {
		t.Errorf("a repeat got code %s, and the balance is %d", code, l.Balance(number))
	}
	if refunded := l.Cancel("STORE001", "OLD"); refunded != 100 || len(l.sales) != maxSales {
		t.Errorf("a cancel returned %d, and the bank remembers %d sales", refunded, len(l.sales))
	}
}
