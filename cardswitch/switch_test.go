package cardswitch

import (
	"os"
	"path/filepath"
	"testing"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/gateway"
)

func TestRouteAndKind(t *testing.T) {
	s := New("400001", []Route{{"4", OurBank}, {"5", HarbourBank}, {"5555", OurBank}}, nil, nil)
	for _, c := range []struct{ card, acquirer, bank, kind string }{
		{"4111111111111111", "400001", OurBank, OnUs},
		{"5100000000000000", "400001", HarbourBank, ThemOnUs},
		{"5555555555554444", "400001", OurBank, OnUs}, // the longest match wins
		{"4111111111111111", "500001", OurBank, UsOnThem},
		{"5100000000000000", "500001", HarbourBank, ""}, // their card in their shop
		{"9999000000000000", "400001", "", ""},
	} {
		e := Entry{Acquirer: c.acquirer, Bank: s.route(c.card)}
		if e.Bank != c.bank || s.kind(e) != c.kind {
			t.Errorf("%s from %s: %q, %q, want %q, %q", c.card, c.acquirer, e.Bank, s.kind(e), c.bank, c.kind)
		}
	}
}

func TestReadRoutes(t *testing.T) {
	banks := map[string]*gateway.BankLine{OurBank: {}}
	for text, want := range map[string]int{"# note\n4, our-bank\n51,our-bank\n": 2, "4,nobody\n": -1, "x,our-bank\n": -1, ",our-bank\n": -1, "4\n": -1} {
		file := filepath.Join(t.TempDir(), "routes.csv")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadRoutes(file, banks); (err != nil) != (want < 0) || err == nil && len(got) != want {
			t.Errorf("%q: %v, %v", text, got, err)
		}
	}
}

// A repeat counts once, and a cancelled sale moves no money.
func TestTotals(t *testing.T) {
	sale := func(kind, id, code string, cents int64) Entry {
		return Entry{Type: cardmsg.Sale, Kind: kind, Terminal: "STORE001", Sale: id, Code: code, Cents: cents}
	}
	cancel := func(kind, id string, cents int64) Entry {
		e := sale(kind, id, cardmsg.Approved, cents)
		e.Type = cardmsg.Cancel
		return e
	}
	got := Totals([]Entry{
		sale(OnUs, "A", "00", 1000), sale(OnUs, "A", "00", 1000), sale(OnUs, "B", "51", 9000),
		sale(ThemOnUs, "C", "00", 2500), sale(ThemOnUs, "D", "00", 700), cancel(ThemOnUs, "D", 700), cancel(ThemOnUs, "D", 700),
		sale(UsOnThem, "E", "", 800), cancel(UsOnThem, "E", 800), sale("", "F", "92", 300),
	})
	want := map[string]Total{OnUs: {1, 1, 1000}, ThemOnUs: {1, 0, 2500}, UsOnThem: {0, 1, 0}}
	for kind, w := range want {
		if got[kind] != w {
			t.Errorf("%s: %+v, want %+v", kind, got[kind], w)
		}
	}
}
