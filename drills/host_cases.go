package drills

// SPOILERS: what went wrong between the payment processor and the bank's computer,
// which the trade calls the host.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
)

const hostTrack = "Talking to the bank"

const (
	oldMember = "400001"

	paysAtOnce  = "One message: it asks for the money and takes it"
	asksFirst   = "Two messages: the first one asks, and the second one captures"
	collectRule = "\n# One message takes the money at once. Two messages ask first, and capture later.\ncredit-cards = %s\n" +
		"\n# How often we capture the money that banks hold for us. 24h is every night.\ncapture-every = %s\n"
)

const memberLetter = `A LETTER FROM YOUR BANK
We are moving to a new computer in the night to Tuesday.

- Its address stays the same.
- Every payment processor gets a new institution ID. Yours is {member}.
- Your old number ends that night.
- Sign on with your number as soon as the line is open.
`

const lineRules = `THE BANK'S RULES FOR LINES
- One line stays open all day, and carries many sales.
- We close a line when nobody has said anything on it for {silence} seconds. A line that nobody uses may be broken, or may belong to nobody.
- When there are no sales, send us an echo test (0800, "are you there?"). That counts as well.
- These rules are the same for every payment processor.
`

const holdRules = `HOW LONG WE KEEP MONEY ASIDE
- 0100 asks us to hold money for a shop. The customer can't spend it.
- We pay it out when the shop's side captures it with 0220.
- After {days} days a hold that nobody has captured ends. Then the customer can spend it again, and nobody has to pay the shop.
`

const shopAgreement = `WHAT THE SHOP AND THE PAYMENT PROCESSOR AGREED
- Debit cards, such as the Bank PIN card: the customer pays at once.
- Credit cards, such as the Everyday card: we ask for the money when the customer orders. We capture it the next night, after the delivery.
`

var hostCases = []drill{
	{
		id: "nobody-signed-on", title: "The line is up, but nothing goes through", track: hostTrack, level: "Medium",
		complaint: "The bank moved to a new computer last night. Our light is **green**, and they say the line is fine. But **not one sale goes through**. How can both be true?",
		questions: []question{
			{
				Title: "Who says no?",
				Do: []string{
					"[[till]] Try to sell something for **$60.00**.",
					"[[messages]] Click your sale. Look at field **39** of the response.",
				},
				Ask: "Which response code does the bank send?",
				Yes: "91 usually means that a bank can't be reached. But this answer came from the bank itself, and at once. So it is there, and it doesn't want to talk about sales.",
			},
			{
				Title: "How did the talk begin?",
				Read:  "A bank doesn't take sales from just anybody. When a line opens, the payment processor first **signs on** with its institution ID, the number that the bank gave it.",
				Do: []string{
					"[[messages]] Tick **Show echo tests**, and type **sign-on** in the Find box.",
					"Click the row. Field **32** says who is calling.",
				},
				Ask: "With which number did the payment processor sign on?",
				Yes: "And the bank answered 58: not permitted to this sender. It keeps the line open, and still says \"I am here\". That is why the light is green.",
			},
		},
		hints: []string{
			"A green light only means that the bank answers \"are you there?\". Try a real sale, and see what the bank says to that.",
			"Look at the very first thing that the two companies said to each other. In Messages, tick Show echo tests, and type sign-on in the Find box.",
			"The bank refused the sign-on with code 58. So it doesn't know that number, or doesn't know it any more. What changed last night?",
			"The bank wrote to you before it moved. The letter is in Papers.",
			"In Settings, put the new number under Payment processor, and press Save and restart. Leave the bank's own number alone.",
		},
		learned: learned{
			Cause:   "The bank gave everybody a new institution ID when it moved to its new computer. The payment processor still signed on with the old one. The bank refused that, kept the line open, and turned every sale away with 91.",
			Work:    "A line has layers: the cable, the connection, the sign-on, and only then the sales. Each one can be fine while the next one is broken, so test them in that order. After every move of a bank's computer, watch the sign-on and then make a real sale.",
			Study:   "Payments: network management messages, sign-on, response codes 58 and 91. Security+: identification of partners, change management.",
			Tell:    "The bank gave us a new number when it moved to its new computer, and our system still used the old one. The line itself was fine, so the light stayed green. We use the new number now, and a test sale went through.",
			Explain: "The line to the bank is up, but every sale is refused. Which steps come between \"connected\" and \"approved\"?",
			Pro:     "In Wireshark, `card.type == \"0810\" && card.code != \"00\"` shows every sign-on that a bank refused. [[packets]] On the command line, `grep sign logs/payment-processor.log logs/bank.log` shows what both sides wrote about it. [[terminal]]",
		},
		breakIt: func(r *run) error {
			r.facts["member"] = fmt.Sprint(between(500_000, 899_999))
			return errors.Join(
				r.add(bankPart, "\n# The payment processor's institution ID. Only this one may sign on.\nsign-on = "+r.facts["member"]+"\n"),
				r.add(companyPart, "\n# Our institution ID at the bank. We sign on with it when a line opens.\nsign-on = "+oldMember+"\n"),
			)
		},
		happen: func(r *run) error {
			for _, card := range []string{"bankpin", "approve", "bankpin"} {
				o, err := r.sell(card, between(51_00, 89_00))
				if err != nil {
					return err
				}
				if o.Status != pos.Offline {
					return fmt.Errorf("a sale ended as %s. Start the case again", o.Status)
				}
			}
			r.answers = []string{cardmsg.BankUnavailable, oldMember}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The bank still only listens to its members"}
			f.OK = r.parts[bankPart].loaded["sign-on"] == r.facts["member"] && r.parts[bankPart].running()
			if !f.OK {
				f.Detail = "The bank's own setting was changed. In real life you can't do that, and the next bank would be just as strict."
			}
			return f
		},
	},
	{
		id: "only-when-quiet", title: "It only happens when it's quiet", track: hostTrack, level: "Hard",
		complaint: "In a quiet hour, a card is refused **now and then**. The customer tries again, and it works. At lunch, with a full shop, it **never happens**. Am I imagining this?",
		questions: []question{
			{
				Title: "Find the moments",
				Do: []string{
					"[[logs]] Type **line closed** in the Find box, and read the reason.",
					"Look at the clock. How regular is it?",
				},
				Ask:     "Who closes the line, again and again?",
				Choices: []string{"The bank", "The payment processor", "The shop"},
				Yes:     "The bank hangs up on purpose, and writes down why: the line went quiet. A second later the payment processor calls again. A sale in that second fails.",
			},
			{
				Title: "How long is too long?",
				Do: []string{
					"[[logs]] Type **line** in the Find box. Compare the time of a **line opened** with the next **line closed**.",
					"[[papers]] The bank has a rule about this.",
				},
				Ask: "After how many seconds of silence does the bank hang up?",
				Yes: "Both say the same, so the bank does what it promised.",
			},
			{
				Title:   "Explain lunch",
				Read:    "A good explanation also says why it works when it works.",
				Ask:     "Why does it never happen in a full shop?",
				Choices: []string{"Every sale breaks the silence", "The bank has more staff at lunch", "A busy line is faster"},
				Yes:     "Every message starts the bank's clock again. In a quiet hour, only our own \"are you there?\" could do that, and it comes too late.",
			},
		},
		hints: []string{
			"A fault that comes and goes has a rhythm. Find the times first, and the reason after that.",
			"In Logs, open a line of the bank that says line closed. The reason is in it.",
			"The bank's rules are in Papers. They also say what a payment processor should do when there are no sales.",
			"How often does the payment processor send its echo test? That is in Settings. Compare it with the bank's rule.",
			"Under Payment processor, make that time shorter than the bank's, such as 5s, and press Save and restart. The bank's rule is the same for everybody, so leave it.",
		},
		learned: learned{
			Cause:   "The bank closes a line after {silence} seconds of silence. The payment processor only sent its echo test, \"are you there?\", once a minute. So in a quiet hour the line was closed again and again, and a sale that came in the second before the next call failed.",
			Work:    "Two sides of a line often have clocks that nobody compared: a bank, a firewall or a load balancer closes what looks unused. The side that wants to keep the line has to speak more often than the shortest of them. Faults like this look like bad luck until somebody writes down the times.",
			Study:   "CCNA: TCP sessions, keepalives and idle timeouts. Payments: echo messages (0800). Security+: availability, log analysis.",
			Tell:    "You weren't imagining it. When there were no sales for a while, the bank closed our line, and a card in that second was refused. We now keep the line awake, so it won't happen in quiet hours any more.",
			Explain: "A fault only shows up when there is little to do. Name two causes that would fit, and say how you would tell them apart.",
			Pro:     "In Wireshark, `tcp.port == {bank} && tcp.flags.fin == 1` shows who closed the line first. [[packets]] On the command line, `grep 'line closed' logs/bank.log` lists every time with its reason. [[terminal]]",
		},
		breakIt: func(r *run) error {
			r.facts["silence"] = fmt.Sprint(between(8, 12))
			return errors.Join(
				r.add(bankPart, "\n# We close a line that has been silent for this long. The same for every payment processor.\nhang-up-after = "+r.facts["silence"]+"s\n"),
				r.add(companyPart, "\n# When there are no sales, we send the bank an echo test, \"are you there?\", this often.\necho-test-every = 1m\n"),
			)
		},
		happen: func(r *run) error {
			r.answers = []string{"The bank", r.facts["silence"], "Every sale breaks the silence"}
			if err := r.normalDay(3); err != nil {
				return err
			}
			// The next sale comes in the second after the bank has hung up.
			hangUps := func() int {
				log, _ := os.ReadFile(r.path("logs", "bank.log"))
				return bytes.Count(log, []byte("line went quiet"))
			}
			for range 3 {
				before := hangUps()
				if !until(15*time.Second, func() bool { return hangUps() > before }) {
					break
				}
				o, err := r.sell("bankpin", between(5_00, 49_00))
				if err != nil || o.Status == pos.Offline {
					return err
				}
			}
			return errors.New("the bank never hung up at the wrong moment. Start the case again")
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The line stays open when nobody buys anything"}
			bank, company := r.parts[bankPart], r.parts[companyPart]
			silence := bank.loaded["hang-up-after"]
			limit, err1 := time.ParseDuration(silence)
			every, err2 := time.ParseDuration(company.loaded["echo-test-every"])
			switch {
			case silence != r.facts["silence"]+"s" || err1 != nil:
				f.Detail = "The bank's rule was changed. It is the same for every payment processor, so you can't have your own."
			case err2 != nil || every >= limit || !company.running():
				f.Detail = "The payment processor still stays silent for longer than the bank allows."
			default:
				f.OK = true
			}
			return f
		},
	},
	{
		id: "gone-at-once", title: "\"You took my money already!\"", track: hostTrack, level: "Easy",
		complaint: "Customers order a cake today, and we deliver it tomorrow. With a credit card, the money should only **leave their account after the delivery**. Since Monday it is gone at once, and they are calling me about it.",
		questions: []question{
			{
				Title: "See what is asked",
				Do: []string{
					"[[till]] Sell something with the **Everyday card**. It is a credit card.",
					"[[messages]] Your sale is at the top. Look at the first number in the column **Type**.",
				},
				Ask: "Which type of message does the payment processor send?",
				Yes: "0200 asks for the money and takes it, in one message. It is right for a debit card in a shop.",
			},
			{
				Title: "What should it be?",
				Do: []string{
					"[[papers]] Read what was agreed for credit cards.",
				},
				Ask:     "Which way fits what was agreed?",
				Choices: []string{paysAtOnce, asksFirst},
				Yes:     "0100 asks, and the bank holds the money. After the delivery, 0220 captures it: only then does the shop get paid.",
			},
			{
				Title:   "Why does it matter?",
				Read:    "The cake falls on the floor, and the order is cancelled.",
				Ask:     "What is better for the customer, if the bank only held the money?",
				Choices: []string{"The bank lets go of it, and nothing has to be sent back", "The bank pays the customer twice", "Nothing, because it takes just as long"},
				Yes:     "Money that was already taken has to travel back, and that can take days. Money that was only on hold never left.",
			},
		},
		hints: []string{
			"The bank only does what it is asked to do. So look at what it was asked.",
			"The type is in Messages. 0200 is one message that does everything. 0100 only asks.",
			"The agreement is in Papers. Compare it with what you saw.",
			"In Settings, the payment processor has a line that says how a credit card pays.",
			"Choose two messages there, and press Save and restart.",
		},
		learned: learned{
			Cause:   "The payment processor had set up this shop to pay with one message for every card. So 0200 took a credit card customer's money at the order, instead of after the delivery.",
			Work:    "Ask every new shop when it delivers. A shop where people carry the goods home can take the money at once. Hotels, web shops and gas stations need two messages, because the final amount or the delivery comes later. Many card rules don't allow a shop to capture before it has sent the goods.",
			Study:   "Payments: single message and dual message, authorization and capture, holds, voids and refunds. Security+: configuration that follows a written agreement.",
			Tell:    "Your shop was set up to take the money at the order, and that was our mistake. From now on, a credit card is only asked, and we take the money the night after the delivery. For orders since Monday, please tell customers that they paid early, but not twice.",
			Explain: "A gas station doesn't know the amount before the tank is full. Which messages would you use, and when?",
			Pro:     "In Wireshark, `card.type == \"0100\" || card.type == \"0200\"` shows both ways of asking. [[packets]] On the command line, `grep only_held logs/bank.log` shows for each sale if the bank took the money or only holds it. [[terminal]]",
		},
		breakIt: func(r *run) error { return r.add(companyPart, fmt.Sprintf(collectRule, "one-message", "24h")) },
		happen: func(r *run) error {
			for _, card := range []string{"approve", "bankpin", "approve"} {
				if _, err := r.sell(card, between(18_00, 49_00)); err != nil {
					return err
				}
			}
			r.answers = []string{cardmsg.Sale, asksFirst, "The bank lets go of it, and nothing has to be sent back"}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The bank only holds a credit card's money"}
			o, err := r.sell("approve", 20_00)
			if err == nil {
				lines, _ := r.bankLog(o.ID)
				for _, b := range lines {
					f.OK = f.OK || b.Held
				}
			}
			if !f.OK {
				f.Detail = "A sale with the Everyday card still takes the money at once."
			}
			return f
		},
	},
	{
		id: "never-paid", title: "Approved, but the shop got nothing", track: hostTrack, level: "Medium",
		complaint: "The bank pays us for **every debit card**, but not for one credit card since Monday. Yet the card terminal said **Approved** each time, for {amount} and all the others. Where is our money?",
		questions: []question{
			{
				Title: "Compare two sales",
				Do: []string{
					"[[messages]] Find the credit card sale of **{amount}**, and the debit card sale of **{debit}**.",
					"Compare the two in the column **Type**.",
				},
				Ask: "Which type of message asked for the {amount}?",
				Yes: "0100 only asks. The bank said yes and holds the money, but it didn't pay anybody yet. The debit card used 0200, which does both.",
			},
			{
				Title: "What never came?",
				Read:  "After 0100, a second message has to take the money. That is called the **capture**, and it carries the auth ID of the first.",
				Do: []string{
					"[[papers]] The bank says which type that is.",
					"[[messages]] Look for it in the list.",
				},
				Ask: "Which type of message is missing?",
				Yes: "Nobody ever asked the bank to pay. So for the bank, everything is in order.",
			},
			{
				Title: "How much time is left?",
				Do: []string{
					"[[papers]] Read how long the bank holds money.",
				},
				Ask: "After how many days does the bank let go of it?",
				Yes: "After that, the customers can spend the money again, and the shop has given its goods away. So this can't wait for next week.",
			},
		},
		hints: []string{
			"Approved means that the bank said yes to a question. Look at what the question was.",
			"In Messages, the credit cards have type 0100 and the debit cards 0200. Papers says what each one does.",
			"The payment processor should capture the money some time later. When does it plan to do that?",
			"In Settings, the payment processor has a line that says how often it captures. How many days are 8760 hours?",
			"Put 24h there, and press Save and restart. Don't change how a credit card pays: then the old sales would never be captured.",
		},
		learned: learned{
			Cause:   "The payment processor was set to capture once in 8760 hours, which is a year, instead of every 24. So the banks said yes and held the money, but nobody asked for it.",
			Work:    "An approval is a promise with an end date. Compare the approved sales with the paid ones every day, because the card terminal can't see the difference. When a shop says \"approved, but not paid\", look for the capture before you ask the bank.",
			Study:   "Payments: authorization, capture, clearing, expired holds, daily reconciliation. Security+: detective controls, monitoring of jobs that run by themselves.",
			Tell:    "Your customers' banks had approved the sales and held the money, but our system never asked for it. That was our mistake. We have now asked for all of them, and the money will arrive with the next payments. From now on this happens every night.",
			Explain: "A sale is approved but never captured. What do the customer, the shop and the bank each see?",
			Pro:     "In Wireshark, `card.type == \"0100\" || card.type == \"0220\"` shows which holds were captured. [[packets]] On the command line, `grep 'money captured' logs/bank.log` lists what the shop will be paid for. [[terminal]]",
		},
		breakIt: func(r *run) error {
			r.facts["days"] = fmt.Sprint(between(5, 9))
			return r.add(companyPart, fmt.Sprintf(collectRule, "two-messages", "8760h"))
		},
		happen: func(r *run) error {
			time.Sleep(1500 * time.Millisecond) // it captures once when it starts, and must be done with that
			r.amount = between(21_00, 29_00)
			debit := between(31_00, 39_00)
			r.facts["debit"] = dollars(debit)
			var held []string
			for _, s := range []struct {
				card  string
				cents int64
			}{{"approve", r.amount}, {"bankpin", debit}, {"approve", between(5_00, 19_00)}} {
				o, err := r.sell(s.card, s.cents)
				if err != nil {
					return err
				}
				if o.Status != pos.Approved {
					return fmt.Errorf("a sale ended as %s. Start the case again", o.Status)
				}
				if s.card == "approve" {
					held = append(held, o.ID)
				}
			}
			r.facts["held"] = strings.Join(held, " ")
			r.answers = []string{cardmsg.Hold, cardmsg.SavedSale, r.facts["days"]}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The old sales are captured, and new ones will be every night"}
			company := r.parts[companyPart]
			every, err := time.ParseDuration(company.loaded["capture-every"])
			collected := func() bool {
				for id := range strings.FieldsSeq(r.facts["held"]) {
					lines, _ := r.bankLog(id)
					found := false
					for _, b := range lines {
						found = found || b.Msg == "money captured" && b.Code == cardmsg.Approved
					}
					if !found {
						return false
					}
				}
				return true
			}
			switch {
			case !until(3*time.Second, collected):
				f.Detail = "The bank still holds the money of the old sales."
			case err != nil || every > 24*time.Hour || company.loaded["credit-cards"] != "two-messages" || !company.running():
				f.Detail = "The old sales are captured, but tomorrow's won't be."
			default:
				f.OK = true
			}
			return f
		},
	},
}
