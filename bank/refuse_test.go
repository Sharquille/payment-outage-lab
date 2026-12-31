package bank

import (
	"testing"

	"payment-outage-lab/cardmsg"
)

func TestReasonsToSayNo(t *testing.T) {
	const enough = 1000_00
	for _, c := range []struct {
		name    string
		account Account
		request Request
		want    string
	}{
		{"nothing wrong", Account{}, Request{Cents: 500_00, ShopKind: "5411"}, cardmsg.Approved},
		{"exactly the limit", Account{}, Request{Cents: 500_00}, cardmsg.Approved},
		{"over the limit", Account{}, Request{Cents: 500_01}, cardmsg.OverLimit},
		{"over the limit, and too poor", Account{Cents: -enough}, Request{Cents: 500_01}, cardmsg.OverLimit},
		{"too poor", Account{Cents: -enough}, Request{Cents: 1}, cardmsg.InsufficientFunds},
		{"a blocked kind of shop", Account{Blocked: []string{"7995"}}, Request{Cents: 1, ShopKind: "7995"}, cardmsg.NotForThisCard},
		{"another kind of shop", Account{Blocked: []string{"7995"}}, Request{Cents: 1, ShopKind: "5411"}, cardmsg.Approved},
		{"stolen, with the right PIN", Account{Refuse: cardmsg.StolenCard, PIN: "1234"}, Request{Cents: 1, PIN: "1234"}, cardmsg.StolenCard},
		{"stolen, with a wrong PIN", Account{Refuse: cardmsg.StolenCard, PIN: "1234"}, Request{Cents: 1, PIN: "9999"}, cardmsg.StolenCard},
	} {
		c.account.Cents += enough
		l := &Ledger{SaleLimit: 500_00}
		if got := l.decide(&account{Account: c.account}, c.request); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
