package drills

// SPOILERS: the declined customers, and the faults behind the other two cases.

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
)

const declineTrack = "Declined cards"

// What a cashier can do about a declined card. Each code fits one of them.
const (
	typeAgain    = "Wrong PIN. Let the customer type it once more"
	lessOrOther  = "There isn't enough money. Ask for another card, or a smaller amount"
	newCard      = "This card is out of date. Ask for another card"
	sayNothing   = "Just say it didn't go through. Don't try again, and tell your supervisor"
	callTheBank  = "The bank gives no reason. Ask for another card. Only they can ask their bank"
	tryInAMoment = "The card is fine, but its bank can't be reached. Try again in a few minutes"
)

func customer(number int, amount, words string) question {
	return question{
		Title: fmt.Sprintf("Customer %d, {%s}", number, amount), Read: words,
		Ask:     "What do you tell Tom?",
		Choices: []string{typeAgain, lessOrOther, newCard, sayNothing, callTheBank, tryInAMoment},
	}
}

// shopKinds are some of the numbers that card companies use for kinds of shop.
const shopKinds = `KINDS OF SHOP
Card companies use a four-digit number for each kind of shop. It is called the
merchant category code, or MCC. A few of them:

5411  Grocery stores and supermarkets
5541  Gas stations
5732  Electronics shops
5812  Restaurants
5912  Pharmacies
7995  Betting and casinos
`

const agreedLimit = 5000_00

var declineCases = []drill{
	{
		id: "six-declines", title: "Six customers, six declines", track: declineTrack, level: "Easy", needs: withSwitch, noSales: true, counted: true,
		complaint: "It's Saturday and I have a queue to the door. Six cards were declined in the last ten minutes, and every customer tells me something else. What do I say to them?",
		questions: []question{
			customer(1, "first", "\"I've had this card for years. It always works.\""),
			customer(2, "second", "\"Is my card broken? How embarrassing.\""),
			customer(3, "third", "\"It's my cousin's card. He said I could use it.\""),
			customer(4, "fourth", "\"I'm in a hurry. Can you just do it again?\""),
			customer(5, "fifth", "\"But I know there is money on it!\""),
			customer(6, "sixth", "\"That's odd. It worked this morning.\""),
		},
		hints: []string{
			"Open the switch report and type a customer's amount in the Find box, such as {first}. That is their sale.",
			"Read the Response column. The two digits are the answer to the sale. Customers guess, and the code doesn't.",
			"Look the code up in the decline codes, beside your tools. It says what the code means. Then ask yourself: could the same card work if you tried it again?",
			"Two of them are easy to mix up. 05 means that the bank says no without a reason. 91 means that nobody could ask the bank, so the card may be fine.",
			"For a card that was reported lost or stolen, 41 or 43, never tell the customer the reason. The person in front of Tom may be the thief, and he shouldn't have to stand up to them.",
		},
		learned: learned{
			Cause:   "Nothing was broken. Six customers got the same word, \"declined\", for six reasons: 54 expired, 51 not enough money, 43 or 41 reported stolen or lost, 55 wrong PIN, 05 no reason given, and 91 bank not reached.",
			Work:    "The most useful question about a declined card is: could the same card work if we try again? After a wrong PIN or an outage, yes. For a stolen or expired card, never, and card companies charge shops that keep trying. Most real refusals are 05 and 51.",
			Study:   "Payments: response codes, hard and soft declines. Security+: handling a suspected fraud, and what not to disclose.",
			Tell:    "Only one of the six typed a wrong PIN, and one bank couldn't be reached, so those two can try again. The others need another card. For customer 3, just say that it didn't go through, and call your supervisor.",
			Explain: "A customer says \"your machine is broken, my card always works\". How do you find out who is right?",
		},
		breakIt: func(r *run) error { return r.useSwitch("") },
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			r.facts = map[string]string{}
			theft := struct{ card, code string }{"stolen", cardmsg.StolenCard}
			if rand.IntN(2) == 0 {
				theft.card, theft.code = "lost", cardmsg.LostCard
			}
			for i, s := range []struct{ name, card, pin, code string }{
				{"first", "expired", "1234", cardmsg.ExpiredCard},
				{"second", "decline", "1234", cardmsg.InsufficientFunds},
				{"third", theft.card, "1234", theft.code},
				{"fourth", "bankpin", "1243", cardmsg.WrongPIN},
				{"fifth", "noreason", "1234", cardmsg.DoNotHonor},
				{"sixth", "bankpin", "1234", cardmsg.BankUnavailable}, // last, because the switch needs time to find the bank again
			} {
				// No two are the same, and no ordinary sale is this large.
				cents := 51_00 + int64(i)*8_00 + between(0, 7_99)
				away := s.code == cardmsg.BankUnavailable
				if away {
					r.stop(harbourPart)
				}
				o, err := r.sellWithPIN(s.card, s.pin, cents)
				if err != nil {
					return err
				}
				// The shop doesn't hear 91, only that it isn't possible now.
				if o.Code != s.code && !(away && o.Status == pos.Offline) {
					return fmt.Errorf("the %s card got code %q, want %s. Start the case again", s.card, o.Code, s.code)
				}
				if away {
					if err := r.start(harbourPart); err != nil {
						return err
					}
				}
				r.facts[s.name] = dollars(cents)
			}
			r.answers = []string{newCard, lessOrOther, sayNothing, typeAgain, callTheBank, tryInAMoment}
			return nil
		},
	},
	{
		id: "big-orders", title: "Every big order bounces", track: declineTrack, level: "Medium",
		complaint: "Since lunch, every big order is declined. A party order for {amount} was refused on two different cards, but a loaf of bread goes through every time. It can't be the customers, can it?",
		questions: []question{
			{Ask: "Which response code do the refused orders get?"},
			pick("Who decides to refuse them?", "The card terminal", "The payment company", "The bank"),
			{Ask: "What is the largest order that still goes through, in dollars?"},
		},
		hints: []string{
			"See it for yourself. On the card terminal, sell something for $20.00 and then something for $900.00, with the same card. The screen shows the code.",
			"Look the code up in the decline codes. It isn't about the card, and it isn't about the money in the account.",
			"Follow the refused sale through every log, with the sale ID from the card terminal's screen: `../scripts/trace.sh <sale ID> logs/*.log`. Did the bank write the code first, in logs/bank.log, or the payment company, in logs/payment-company.log?",
			"That part has a limit for one sale. Read the end of its settings: `cat settings/bank.conf`. The note above the limit says what was agreed.",
			"Put the agreed limit back in settings/bank.conf, and restart the bank. Don't take the limit away: it is there to stop thieves from emptying an account in one go.",
		},
		learned: learned{
			Cause:   "Somebody at the bank had typed the limit for one sale with a zero too few: $500 instead of $5,000. Every larger sale got code 61, over the limit, whatever the card was.",
			Work:    "Look for what the refused sales share. Different customers, different cards, but all large: so it isn't the customers, it's a rule. When a code suddenly appears for everybody, somebody changed something.",
			Study:   "Payments: response code 61, spending limits. Security+: change management, and a limit as a control that must not simply be removed.",
			Tell:    "Your customers and their cards were fine. The bank had set its limit for one sale too low by mistake, so it refused everything over $500. It is back at $5,000, and the party order will go through now.",
			Explain: "Small sales work and large ones don't. Name three possible reasons, and how you would tell them apart.",
		},
		breakIt: func(r *run) error {
			return r.add(bankPart, "\n# The most that one sale may be, in dollars. Agreed with the shop: 5000.00\nsale-limit = 500.00\n")
		},
		happen: func(r *run) error {
			r.amount = between(610_00, 890_00)
			if err := r.normalDay(3); err != nil {
				return err
			}
			for _, card := range []string{"approve", "bankpin", "approve"} {
				o, err := r.sell(card, r.amount)
				if err != nil {
					return err
				}
				if o.Code != cardmsg.OverLimit {
					return fmt.Errorf("the big order got code %q. Start the case again", o.Code)
				}
			}
			r.answers = []string{cardmsg.OverLimit, "The bank", "500"}
			return r.normalDay(2)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "A big order goes through, and the bank still has its agreed limit"}
			big, err := r.sell("approve", agreedLimit)
			if err != nil || big.Status != pos.Approved {
				f.Detail = "An order for " + dollars(agreedLimit) + " is still refused."
				return f
			}
			over, err := r.sell("approve", agreedLimit+1)
			f.OK = err == nil && over.Code == cardmsg.OverLimit
			if !f.OK {
				f.Detail = "Now the bank accepts any amount. The limit protects customers, so set it to what was agreed."
			}
			return f
		},
	},
	{
		id: "wrong-kind-of-shop", title: "\"My bank says my card is fine\"", track: declineTrack, level: "Medium",
		complaint: "Since our new account started on Monday, a few customers are declined every day. One of them called her bank from the counter. They said: \"Your card is fine. You asked us to block that kind of shop.\" We sell vegetables!",
		questions: []question{
			{Ask: "Which response code do those customers get?"},
			{Ask: "Which kind of shop do we say that we are? Give the four-digit number from the message."},
		},
		hints: []string{
			"See it for yourself. On the card terminal, sell something with the Everyday card, and then with the Bank PIN card. One customer blocked something at her bank, and the other didn't.",
			"Every sale tells the bank what kind of shop it comes from. In Wireshark, use the filter `card.type == \"0200\"`, click a sale, and open Card message. Field 18 is the kind of shop.",
			"What does that number stand for? `cat settings/shop-kinds.txt`",
			"Who writes that number into the message? Look for it in settings/checkout.conf and in settings/payment-company.conf. Only one of them has it.",
			"Put the number for a grocery shop on the shop-kind line of settings/payment-company.conf, and restart the payment company.",
		},
		learned: learned{
			Cause:   "The payment company had set up the new account as a betting shop, 7995, instead of a grocery shop, 5411. Customers who had blocked betting at their bank got code 57: not allowed for this card.",
			Work:    "The kind of shop is one of the first things to check on a new account. It decides which cards are refused, which fees the shop pays, and what the bank's fraud systems think of a sale. The customer's bank was right, and so was the customer.",
			Study:   "Payments: merchant category codes, response code 57, setting up a new merchant. Security+: configuration mistakes, and rules that depend on correct data.",
			Tell:    "Your new account was set up as a betting shop by mistake, so customers who block betting were refused. Their cards are fine. It says grocery shop now, and those customers can pay again. Please tell them that it was our mistake and not theirs.",
			Explain: "The bank says the card is fine, and the shop says the card terminal is fine. What else travels with a sale that could cause a refusal?",
		},
		breakIt: func(r *run) error {
			return errors.Join(
				r.add(companyPart, "\n# The kind of shop, as a merchant category code. See settings/shop-kinds.txt.\nshop-kind = 7995\n"),
				os.WriteFile(r.path("settings", "shop-kinds.txt"), []byte(shopKinds), 0o644),
			)
		},
		happen: func(r *run) error {
			for _, card := range []string{"bankpin", "approve", "bankpin", "approve"} {
				if _, err := r.sell(card, between(300, 4900)); err != nil {
					return err
				}
			}
			r.answers = []string{cardmsg.NotForThisCard, "7995"}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Every sale says that it comes from a grocery shop"}
			kind, given := r.parts[companyPart].loaded["shop-kind"]
			f.OK = (kind == "5411" || !given) && r.parts[companyPart].running() // groceries is the normal value
			if !f.OK {
				f.Detail = "The payment company that is running now still says something else."
			}
			return f
		},
	},
}
