package drills

// SPOILERS: faults and answers of the switch drills.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"encoding/json"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/cardswitch"
	"payment-outage-lab/chip"
	"payment-outage-lab/pos"
	"payment-outage-lab/safefile"
)

const (
	routesNote = `# Which bank issued a card, by its first digits. The longest match wins.
# Each line is: first digits,bank
`
	routes = routesNote + `4,our-bank
5,harbour-bank
`
)

const harbourNotice = `HARBOUR BANK - NOTICE TO CONNECTED SWITCHES

From midnight, every line to Harbour Bank must be encrypted with TLS 1.3.
Lines that are not encrypted will be closed without an answer.
Check our certificate against ca.pem.
`

// useSwitch puts the switch between the payment processor and the two banks.
func (r *run) useSwitch(extraRoute string) error {
	return errors.Join(
		os.WriteFile(r.path("settings", "routes.csv"), []byte(routes+extraRoute), 0o644),
		r.set(bankPart, "settings", "certs/our-bank.json"),
		r.set(companyPart, "bank", r.at("switch")),
		r.add(companyPart, "\n# This payment processor's number. The switch uses it to tell whose shop a sale is from.\nacquirer = 400001\n"),
	)
}

var switchDrills = []drill{
	{
		id: "someone-elses-shop", title: "Someone else's shop", track: "The switch", level: "Medium", needs: withSwitch, noSales: true,
		complaint: "I need two answers before we close. A customer of ours **doesn't recognise a payment of {amount}** and wants its auth ID to show the shop. And the finance team asks **what Harbour Bank owes us** today.",
		questions: []question{
			{
				Title: "Find the payment",
				Do: []string{
					"[[switch]] Type **{amount}** in the Find box.",
				},
				Ask: "What is the auth ID of the {amount} sale?",
				Yes: "With this ID, our bank said yes to this sale. The shop can look it up too.",
			},
			{
				Title: "Whose card, whose shop?",
				Read:  "The first word is whose **card** it is, and the last is whose **shop**.",
				Do: []string{
					"The same row says which kind it is.",
				},
				Ask:     "What kind of sale is it?",
				Choices: []string{cardswitch.OnUs, cardswitch.ThemOnUs, cardswitch.UsOnThem},
				Yes:     "Our card, in a shop that belongs to Harbour Bank. We are the issuer, and they are the acquirer. So the shop is real, and she may simply not know its name.",
			},
			{
				Title: "Who owes whom?",
				Read:  "The **card's** bank pays the **shop's** bank.",
				Do: []string{
					"Look at the totals, at the top of the report. One of them they owe us, and one we owe them.",
				},
				Ask: "After the two banks set their totals against each other, how much does Harbour Bank owe us, in dollars?",
				Yes: "Only this difference moves between the banks. That is called net settlement.",
			},
		},
		hints: []string{
			"A switch looks at a card's first digits to see which bank issued it. In this lab, cards that start with 4 are ours, and cards that start with 5 are Harbour Bank's.",
			"Type the amount in the switch report's Find box. The auth ID is the bank's proof that it said yes.",
			"Two questions name any sale. Whose shop? Whose card? Both ours is on-us. Our shop with their card is them-on-us. Their shop with our card is us-on-them.",
			"Follow the money. The bank that issued the card pays the shop's side. So Harbour Bank owes us for them-on-us, and we owe Harbour Bank for us-on-them. On-us stays in the house.",
			"Only approved sales count. Take the us-on-them total away from the them-on-us total.",
		},
		learned: learned{
			Cause:   "Nothing was broken. The customer had used our card in a shop that belongs to Harbour Bank, so it was us-on-them. The banks only move the difference between the two totals, which is called net settlement.",
			Work:    "This is daily work in card operations. The kind of sale decides who earns the fee, who answers the customer, and who handles a dispute. The auth ID, STAN and sale ID are how two banks agree that they are talking about the same sale.",
			Study:   "Payments: issuer, acquirer, switch, BIN routing, clearing and net settlement.",
			Tell:    "I found your payment. It was made with your card at Harbour Cafe, a shop that uses Harbour Bank, and we approved it. Here is the auth ID to show them. If you don't recognise the shop, tell me now and I will block the card.",
			Explain: "Explain on-us, them-on-us and us-on-them to someone in the finance team, and say who pays whom.",
		},
		breakIt: func(r *run) error { return r.useSwitch("") },
		happen: func(r *run) error {
			for range 3 {
				if _, err := r.sell("approve", between(1000, 9000)); err != nil {
					return err
				}
				if _, err := r.sell("bankpin", between(11000, 19000)); err != nil {
					return err
				}
			}
			if _, err := r.sell("decline", between(3000, 9000)); err != nil {
				return err
			}
			r.amount = between(5100, 6000)
			auth := ""
			for i, cents := range []int64{between(1000, 4900), r.amount, between(1000, 4900), between(1000, 4900)} {
				code, approval, err := r.harbourShop(cents)
				if err != nil || code != cardmsg.Approved {
					return fmt.Errorf("a sale in Harbour's shop failed: %s %w", code, err)
				}
				if i == 1 {
					auth = approval
				}
			}
			r.answers = []string{auth, cardswitch.UsOnThem, ""}
			return nil
		},
		refresh: func(r *run) error {
			var report struct{ Totals map[string]cardswitch.Total }
			if err := r.switchReport(&report); err != nil {
				return err
			}
			r.answers[2] = dollars(report.Totals[cardswitch.ThemOnUs].Cents - report.Totals[cardswitch.UsOnThem].Cents)
			return nil
		},
	},
	{
		id: "turned-away", title: "Turned away", track: "The switch", level: "Medium", needs: withSwitch,
		complaint: "Since this morning, customers of Harbour Bank are told \"**invalid card number**\" in our shops. Harbour Bank says: \"**We never saw those sales.**\" Our own cards are fine. Where do those sales go?",
		questions: []question{
			{
				Title: "Be the customer",
				Do: []string{
					"[[till]] Pay with the **Bank PIN card**. It belongs to Harbour Bank.",
					"[[switch]] Find that sale, and look at **Sent to**.",
				},
				Ask:     "Which bank did the switch send this card to?",
				Choices: []string{"Our bank", "Harbour Bank"},
				Yes:     "Our bank has never heard of this card, so it says 14, invalid card number. Harbour Bank told the truth.",
			},
		},
		hints: []string{
			"Sell something with the Bank PIN card, which belongs to Harbour Bank. Then find that sale in the switch report.",
			"Code 14 means invalid card number. A bank says that when a card isn't one of its own. Which bank was asked?",
			"The first digits of a card say which bank it belongs to. In Messages, open that sale, and look at how its card number begins.",
			"The switch chooses the bank from a list of first digits. It is in Settings, under Switch. Two lines match this card, and the longest match wins, as it does in a router.",
			"Delete the longer line that sends Harbour's cards to our bank, and press Save and restart.",
		},
		learned: learned{
			Cause:   "Someone had added a longer route, so one group of Harbour Bank's cards went to our bank. Our bank had never heard of them and said so. Harbour Bank told the truth: it never saw the sales.",
			Work:    "The first digits of a card are called the BIN, and card networks send new BIN lists all the time. A bad list turns away one bank's customers and nobody else's. Always ask who gave the answer: a decline from the wrong bank looks exactly like a decline from the right one.",
			Study:   "CCNA: longest prefix match in a routing table. Security+: change control and testing.",
			Tell:    "Harbour Bank's customers were refused because our switch sent their cards to the wrong bank. Their cards and accounts are fine. It is corrected, and they can pay again now.",
			Explain: "How is a switch's BIN table like a router's routing table?",
			Pro:     "In Wireshark, `card.number == \"5555555555554444\"` shows to which port each message goes. Our bank is on {bank}, and Harbour Bank is on {harbour}. [[packets]] On the command line, `cat settings/routes.csv` shows the switch's list. [[terminal]]",
		},
		breakIt: func(r *run) error { return r.useSwitch("5555,our-bank\n") },
		happen: func(r *run) error {
			r.answers = []string{"Our bank"}
			return r.normalDay(4)
		},
	},
	{
		id: "who-said-no", title: "Who said no?", track: "The switch", level: "Hard", needs: withSwitch,
		complaint: "My customers get \"**Not possible now**\" on your card terminal, since midnight. Your own cards work, and the light is green, I hear. We are up. And **we told you about the change last week**! What is going on over there?",
		questions: []question{
			{
				Title: "Be the customer",
				Do: []string{
					"[[till]] Pay with the **Bank PIN card**, which belongs to Harbour Bank.",
					"[[switch]] Find that sale, and read its **response**.",
				},
				Ask: "Which response code is in the switch report for those cards?",
				Yes: "91: the issuing bank can't be reached.",
			},
			{
				Title: "Who wrote that?",
				Do: []string{
					"[[connections]] How far does the switch get with Harbour Bank, on port **{harbour}**?",
				},
				Ask:     "Who decided on that code?",
				Choices: []string{"Harbour Bank", "The switch"},
				Yes:     "Harbour Bank hung up without a word. So the switch wrote 91 by itself. A bank that can't be reached can't send a code.",
			},
		},
		hints: []string{
			"The card terminal's light only shows that it can reach the switch. The trouble is one step further. Try the Bank PIN card, then open the switch report.",
			"Code 91 means the issuing bank can't be reached. A bank that can't be reached can't send a code, so somebody else must have written it.",
			"In Connections, click the call to Harbour Bank. The switch asks \"are you there?\" in plain text, and the other side hangs up. Read Harbour's side of it in Logs.",
			"Harbour expected an encrypted line. Look for the change they mentioned, in Papers.",
			"In Settings, the switch has a check for Harbour's certificate that is switched off. Switch it on, and press Save and restart. Harbour's own settings aren't yours to change.",
		},
		learned: learned{
			Cause:   "Harbour Bank had started to accept only encrypted lines. The switch still spoke plain text, so Harbour hung up on it. The switch then answered 91 by itself.",
			Work:    "Knowing who wrote a response code saves hours. 51, 55 and 14 come from the issuing bank. 91 and 92 often come from a switch on the way. The notice had been sent, and nobody acted on it, so the lasting repair is to decide who reads those notices.",
			Study:   "Security+: TLS, third-party risk, change management. CCNA: working out which hop fails.",
			Tell:    "Harbour Bank's cards were refused because Harbour changed how it connects at midnight and our switch wasn't updated. It is now, and those cards work. The notice was sent to us, so we are changing who receives them.",
			Explain: "A sale is refused with code 91. Who might have sent it, and how do you find out?",
			Pro:     "In Wireshark, `tcp.port == {harbour}` shows the switch's line to Harbour Bank. [[packets]] On the command line, `tail -4 logs/harbour-bank.log` is Harbour's side of it, and `cat settings/harbour-notice.txt` the notice. [[terminal]]",
		},
		breakIt: func(r *run) error {
			return errors.Join(
				r.useSwitch(""),
				os.WriteFile(r.path("settings", "harbour-notice.txt"), []byte(harbourNotice), 0o644),
				r.set(harbourPart, "cert", "certs/bank.pem"),
				r.set(harbourPart, "key", "certs/bank-key.pem"),
			)
		},
		happen: func(r *run) error {
			r.answers = []string{cardmsg.BankUnavailable, "The switch"}
			return r.normalDay(4)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Harbour Bank still turns away lines that anyone can read"}
			f.OK = !r.answersPlainly("harbour", switchPart)
			if !f.OK {
				f.Detail = "Harbour Bank now accepts plain text. Its settings aren't yours to change, so put them back and repair your own side."
			}
			return f
		},
	},
}

// report is the address of the switch report.
func (l *lab) report() string {
	return fmt.Sprintf("http://%s:%d/", l.place.web("report"), l.ports.Report)
}

func (r *run) switchReport(into any) error {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(r.report() + "api/journal")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(into)
}

// harbourShop makes a sale with our everyday card in a shop that belongs to
// Harbour Bank. It reaches the switch without our payment processor.
func (r *run) harbourShop(cents int64) (code, approval string, err error) {
	var cards []chip.Card
	if err := safefile.Read(r.path("certs", "cards.json"), &cards); err != nil {
		return "", "", err
	}
	card, err := chip.Insert(cards[0], r.path("harbour-shop-card.json"))
	if err != nil {
		return "", "", err
	}
	sale := chip.Sale{ID: pos.NewSaleID(), Terminal: "HARBOR01", Cents: cents}
	proof, err := card.Start(sale, "1234")
	if err != nil {
		return "", "", err
	}
	address, err := r.place.from(harbourPart, r.at("switch"))
	if err != nil {
		return "", "", err
	}
	line, err := cardmsg.Dialer(address)
	if err != nil {
		return "", "", err
	}
	if err := line.Connect(); err != nil {
		return "", "", err
	}
	defer line.Close()
	message, err := cardmsg.Pack(cardmsg.Message{
		Type: cardmsg.Sale, Card: card.Number(), ProcessingCode: cardmsg.Purchase, Amount: cents, SaleID: sale.ID,
		Terminal: sale.Terminal, Currency: cardmsg.USD, Acquirer: "500001", Chip: &proof,
		Entry: cardmsg.ChipRead, ShopKind: "5812", ShopID: "HARBOURCAFE0001", Shop: cardmsg.Place("HARBOUR CAFE", "SAMPLETOWN", "NY", "US"),
		Trace: fmt.Sprintf("%06d", between(1, 999999)), SentAt: time.Now().UTC().Format("0102150405"),
	})
	if err != nil {
		return "", "", err
	}
	reply, err := line.Send(message)
	if err != nil {
		return "", "", err
	}
	m, err := cardmsg.Unpack(reply)
	return m.Code, m.Approval, err
}
