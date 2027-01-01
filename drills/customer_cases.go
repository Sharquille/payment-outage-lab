package drills

// SPOILERS: how a bank makes sure that it is really the customer who pays, and
// what goes wrong with it.

import (
	"errors"
	"fmt"
	"os"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
	"payment-outage-lab/till"
)

const customerTrack = "Checking the customer"

const (
	shopTap = "\n# The most that a customer can pay with a tap, in dollars. Above it, the card goes\n# in and the customer types the PIN.\ntap-limit = %s\n"
	bankTap = "\n# The most that we pay for a tap, in dollars. Above it, we want a PIN. The same for\n# every shop.\ntap-limit = %s\n"

	webShop = "\n# The web shop's payment page. Customers get the files in this folder.\nweb-shop = web-shop\n" +
		"\n# Ask customers of the web shop to say yes in their bank's app.\nweb-shop-confirm = true\n"
	bankOnline   = "\n# The most that we pay for an online order without the customer's yes, in dollars.\n# The same for every shop.\nonline-limit = %s\n"
	companyProof = "\n# What we do with the proof that an online customer said yes.\ncustomer-proof = %s\n"
)

const tapRules = `WHEN A CUSTOMER TAPS THE CARD
- Up to ${limit}, a tap is enough. Nobody types a PIN, and the queue moves.
- Above ${limit}, the card goes into the card terminal, and the customer types the PIN.
- The card terminal has to know this limit, and ask for the card by itself. If it sends us a larger tap anyway, we answer 65.
- The limit is the same for every shop. Whoever finds a lost card can tap it as well, so it keeps the loss small.
`

const onlineRules = `ORDERS IN A WEB SHOP
- Nobody can type a PIN in a web shop. Above ${limit}, we ask the customer in our app: is this you?
- If the customer says yes, the shop gets a proof. It only fits this one order.
- We want to see the answer in field 48 of the sale:
    05  the customer said yes. The proof follows.
    07  there is no proof that the customer said yes.
- Without a proof, we answer 65.
`

// openWebShop puts the payment page in place.
func (r *run) openWebShop() error {
	return errors.Join(os.CopyFS(r.path("web-shop"), till.ShopFiles()), r.add(checkoutPart, webShop))
}

const (
	noPINTyped = "That somebody typed the PIN"
	proofLost  = "The payment processor"
)

var customerCases = []drill{
	{
		id: "only-small-taps", title: "A sandwich works, a full basket doesn't", track: customerTrack, level: "Easy",
		complaint: "Customers **tap** their card, and for a sandwich that works. With a full basket, the **same card is refused**. Then they put it in, type the PIN, and it pays. Is our reader broken?",
		questions: []question{
			{
				Title: "See both",
				Do: []string{
					"[[till]] Sell something for **{big}** with the Everyday card, and choose **Tap**.",
					"Do the same again, and choose **Insert**.",
					"[[messages]] Click the sale that was refused. Field **39** says why.",
				},
				Ask: "Which response code did the tap get?",
				Yes: "The bank doesn't say that the card is bad, or that there is no money. It first wants to be sure that it is the customer. Visa has a code of its own for this, 1A.",
			},
			{
				Title: "Find the difference",
				Do: []string{
					"[[messages]] Compare the request of your two sales, line by line.",
					"Look at field **22**, and at the **PIN check** in field 55.",
				},
				Ask:     "What was missing in the tap?",
				Choices: []string{noPINTyped, "The card number", "The signature of the chip"},
				Yes:     "The chip signed both sales, so the card was there both times. But a thief who finds a card can tap it too.",
			},
			{
				Title: "What was agreed?",
				Do: []string{
					"[[papers]] Read what the bank wrote about taps.",
				},
				Ask: "Up to how many dollars does the bank accept a tap?",
				Yes: "Above that, the card terminal should have asked for the card and the PIN by itself. Ours sent the tap to the bank, and the customer got a no.",
			},
		},
		hints: []string{
			"The reader works, because small taps go through. So look for the point where a yes turns into a no.",
			"In Messages, field 22 starts with 07 for a tap, and with 05 for a card that was put in. The PIN check is one of the lines from the chip.",
			"The bank's limit is in Papers. The card terminal has a limit for taps as well. Are they the same?",
			"In Settings, the largest tap is under Checkout.",
			"Type the bank's limit there, and press Save and restart. Leave the bank's own limit alone: it is the same for every shop.",
		},
		learned: learned{
			Cause:   "The card terminal let customers tap up to $250, but the bank only accepts a tap up to ${limit}. So everything between the two was sent without a PIN, and the bank refused it with 65.",
			Work:    "A tap is quick because nobody checks who holds the card. Banks and card networks allow that for small amounts, and the limits differ from country to country. A card terminal keeps its own copy of them, and somebody has to change it when the limit changes. When only taps fail, or only above some amount, compare the two limits before anyone replaces the reader. Code 65 has an older meaning too: the card was used too often. Ask which one the bank means.",
			Study:   "Payments: contactless limits, cardholder verification (CVM), response codes 65 and 1A. Security+: something you have and something you know, risk acceptance.",
			Tell:    "Your reader is fine. It let customers tap for more than their banks accept, so the banks said no. From now on it asks for the card and the PIN above ${limit}. Smaller sales still work with a tap.",
			Explain: "Why does a bank pay for a tapped sandwich without a PIN, but not for a tapped television?",
			Pro:     "In Wireshark, `card.entry == \"071\"` shows every tap. The response has no such field, so filter on the sale ID, `card.sale`, to see how one ended. [[packets]] On the command line, `grep 'not asked for' logs/bank.log` shows every sale without a PIN. [[terminal]]",
		},
		breakIt: func(r *run) error {
			limit := between(6, 12) * 10
			r.facts["limit"], r.facts["big"] = fmt.Sprint(limit), dollars((limit+between(15, 60))*100+between(1, 99))
			return errors.Join(
				r.add(checkoutPart, fmt.Sprintf(shopTap, "250.00")),
				r.add(bankPart, fmt.Sprintf(bankTap, r.facts["limit"]+".00")),
			)
		},
		happen: func(r *run) error {
			if err := r.normalDay(1); err != nil {
				return err
			}
			for _, sale := range []struct {
				cents int64
				code  string
			}{{between(5_00, 12_00), cardmsg.Approved}, {between(130_00, 160_00), cardmsg.NeedsCheck}, {between(13_00, 19_00), cardmsg.Approved}} {
				o, err := r.tap("bankpin", sale.cents)
				if err != nil {
					return err
				}
				if o.Code != sale.code {
					return fmt.Errorf("a tap ended as %s %s. Start the case again", o.Status, o.Code)
				}
			}
			r.answers = []string{cardmsg.NeedsCheck, noPINTyped, r.facts["limit"]}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "A small sale can be tapped, and a large one asks for the card"}
			limit, bank := int64(0), r.parts[bankPart]
			fmt.Sscan(r.facts["limit"], &limit)
			if bank.loaded["tap-limit"] != r.facts["limit"]+".00" || !bank.running() {
				f.Detail = "The bank's limit was changed. In real life you can't do that, and it is there to keep thieves' taps small."
				return f
			}
			small, err1 := r.tap("bankpin", limit*100)
			large, err2 := r.tap("bankpin", limit*100+1)
			switch {
			case err1 != nil || err2 != nil:
				f.Detail = "The card terminal stopped answering."
			case small.Status != pos.Approved:
				f.Detail = "A tap that the bank accepts no longer works."
			case large.Code != "" || large.Status != pos.Declined:
				f.Detail = "The card terminal still sends taps to the bank that are too large."
			default:
				f.OK = true
			}
			return f
		},
	},
	{
		id: "yes-on-the-phone", title: "\"But I did say yes!\"", track: customerTrack, level: "Medium",
		complaint: "Our web shop hasn't sold anything since last night. Customers get a question in **their bank's app**, and they press **Yes**. Then their order is refused. The bank tells them that **nobody ever said yes**. Who is right?",
		questions: []question{
			{
				Title: "Be the customer",
				Do: []string{
					"[[shop]] Pay with the Everyday card, and press **Yes, it's me** on the phone.",
					"[[messages]] Your order is at the top. Click it, and look at field **39**.",
				},
				Ask: "Which response code does the bank send?",
				Yes: "The bank first wants to be sure that it is the customer. But you have just told it so!",
			},
			{
				Title: "What did the bank hear?",
				Read:  "When the customer says yes, the shop gets a **proof** of it. The proof has to travel to the bank together with the sale.",
				Do: []string{
					"[[papers]] The bank says in which field it looks, and what the first two digits mean.",
					"[[messages]] Look at that field in your order.",
				},
				Ask: "Which two digits did the bank get there?",
				Yes: "So the bank isn't lying. It was told that there is no proof. The customer isn't lying either. The proof got lost on the way.",
			},
			{
				Title: "Follow the proof",
				Do: []string{
					"[[messages]] Copy the sale ID of your order, field **37**.",
					"[[logs]] Paste it into the Find box, and read the lines from the bottom up.",
				},
				Ask:     "Who had the proof last?",
				Choices: []string{"The web shop", proofLost, "The bank"},
				Yes:     "The web shop handed it over, and the payment processor wrote down what it did with it.",
			},
		},
		hints: []string{
			"Don't choose a side yet. Both can be right, if something was lost between them.",
			"Field 48 only exists in online orders. Click your order in Messages, and look for Customer's confirmation.",
			"In Logs, the oldest line is at the bottom. Look for the word proof in the lines of the checkout and of the payment processor.",
			"In Settings, the payment processor has a line about the proof. What does it do with it, and what should it do?",
			"Choose Pass it on to the bank, and press Save and restart. Don't stop asking the customers, and leave the bank's rule alone.",
		},
		learned: learned{
			Cause:   "The payment processor got the proof, and kept it in its own books instead of passing it on. So the bank saw 07, no proof, and refused every order with 65.",
			Work:    "Confirming an online order in the bank's app is called 3-D Secure. It takes two steps that people mix up: first the customer proves who they are, and then the sale is sent, with the result of the first step in it. If orders fail although customers confirmed, check if that result really arrived. The two digits are called the ECI, and the proof the CAVV. Without them, the shop also loses its protection: with a proof, the issuing bank usually pays for a stolen card, and without one the shop does.",
			Study:   "Payments: 3-D Secure, ECI, CAVV, soft declines, liability shift. Security+: multifactor authentication, non-repudiation.",
			Tell:    "You were right, and so was your bank. You said yes, but our payment processor didn't pass it on. That is repaired, and you can order again. You weren't charged for the orders that were refused.",
			Explain: "A customer confirmed the order in the app, and the bank still refuses it. Which two steps would you look at, and how can you tell which one failed?",
			Pro:     "In Wireshark, `card.confirmed` shows every online order, with field 48. [[packets]] On the command line, `grep proof logs/checkout.log logs/payment-processor.log` shows who had it and what they did with it. [[terminal]]",
		},
		breakIt: func(r *run) error {
			r.facts["limit"] = fmt.Sprint(between(20, 35))
			return errors.Join(
				r.openWebShop(),
				r.add(bankPart, fmt.Sprintf(bankOnline, r.facts["limit"]+".00")),
				r.add(companyPart, fmt.Sprintf(companyProof, "keep")),
			)
		},
		happen: func(r *run) error {
			for range 2 {
				if err := r.normalDay(1); err != nil {
					return err
				}
				o, err := r.order(true)
				if err != nil {
					return err
				}
				if o.Code != cardmsg.NeedsCheck {
					return fmt.Errorf("an order ended as %s %s. Start the case again", o.Status, o.Code)
				}
			}
			r.answers = []string{cardmsg.NeedsCheck, cardmsg.NotConfirmed, proofLost}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "An order that the customer confirmed is paid"}
			asked, err1 := r.order(false)
			paid, err2 := r.order(true)
			switch bank := r.parts[bankPart]; {
			case err1 != nil || err2 != nil:
				f.Detail = "The web shop no longer takes orders."
			case bank.loaded["online-limit"] != r.facts["limit"]+".00" || !bank.running():
				f.Detail = "The bank's rule was changed. In real life you can't do that, and a thief could order with any copied number."
			case asked.Status != "confirm":
				f.Detail = "The web shop no longer asks its customers."
			case paid.Status != pos.Approved:
				f.Detail = "The customer said yes, and the bank still refuses the order."
			default:
				f.OK = true
			}
			return f
		},
	},
}
