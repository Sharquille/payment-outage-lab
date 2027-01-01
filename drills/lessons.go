package drills

// SPOILERS: the beginner lessons and their answers.

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/cardswitch"
)

const lessonTrack = "Start here: how a card pays"

// Answers of the lesson about messages.
const (
	chipThere = "Hardly. The chip was read, so the card was there"
	rightPIN  = "Try again with the right PIN"
	otherCard = "Use another card. There isn't enough money on this one"
	lineDead  = "The line or the bank has a problem, and no customer has noticed yet"
)

// Nothing is broken in a lesson. The learner reads a little, does something on
// the live system, and answers from what they see.
var lessons = []drill{
	{
		id: "one-sale", title: "One sale, from card to yes", track: lessonTrack, level: "Lesson 1", lesson: true, noSales: true, needs: withSwitch,
		complaint: "You pay by card, and a second later the card terminal says Approved. **Four companies** just talked to each other.",
		questions: []question{
			{
				Title:   "Who decides?",
				Read:    "The road is at the top of this page. The shop, which the trade calls the **merchant**, asks: **can this card pay this much?** The others pass the question on, until somebody can answer it.",
				Ask:     "Who decides if the card may pay?",
				Choices: []string{"The merchant", "The payment processor", "The switch", "The issuing bank"},
				Yes:     "Only the issuing bank, the one that gave out the card, knows how much money is there. The payment processor carries the question for the shop, and the switch finds the right bank by the card number.",
			},
			{
				Title: "Sell something",
				Do: []string{
					"[[till]] Type an amount from $10.00 to $49.99. For $12.50, press 1, 2, 5, 0.",
					"Pick the **Everyday card**, type the PIN **1234**, and press OK.",
					"[[report]] Your sale is at the top. Click it to see its **sale ID**.",
				},
				Ask: "What is your sale's ID?",
				Yes: "Every company on the road writes down this ID. That is how you follow one sale through all of them.",
			},
			{
				Title: "Follow it",
				Do: []string{
					"[[logs]] Type your sale ID in the Find box.",
					"Count the **different names** in the list.",
				},
				Ask: "How many different programs wrote about your sale?",
				Yes: "The checkout, which is the computer behind the card terminal, the payment processor, the switch and the bank. One sale, four notebooks.",
			},
			{
				Title: "Get the proof",
				Do: []string{
					"[[switch]] Find your sale. The newest is at the top.",
					"Look for its **auth ID**, short for authorization ID.",
				},
				Ask: "What is the auth ID of your sale?",
				Yes: "With this ID, the bank proves that it said yes. If anyone ever doubts it, this is what you show. Receipts often call it the approval code.",
			},
		},
		hints: []string{
			"The shop, the payment processor and the switch only pass the question on. Who can see how much money the customer has?",
			"The sale ID is 12 letters and digits, at the bottom of the opened sale in the sales report. Use the newest one.",
			"In the logs, count each name once, even if it wrote several lines. The auth ID has 6 digits, in the switch report's own column.",
		},
		learned: learned{
			Cause:   "The checkout asks, the payment processor and the switch pass it on, and the issuing bank decides. The answer comes back with a response code and an auth ID. The issuing bank is also called the issuer. The merchant has a bank too, the acquirer, and the payment processor works for it.",
			Work:    "Almost every payment problem starts with \"which of these companies said no, or said nothing?\" One ID that follows the sale through every log is how you find out.",
			Study:   "Payments: merchant, payment processor, acquirer, switch, issuer, authorization.",
			Tell:    "When I pay by card, the shop asks my bank a question through a few middlemen: can this card pay this much? My bank says yes or no in about a second. The yes comes with a number that proves it.",
			Explain: "Name the four companies between a card and an approval, and say what each one does.",
			Pro:     "On a real server there is no page like this one. Engineers open the command line. [[terminal]] There, `../scripts/trace.sh <sale ID> logs/*.log` puts every line about one sale in order of time. The payment processor's program is called gateway in that list.",
		},
		breakIt: func(r *run) error { return r.useSwitch("") },
		happen:  func(r *run) error { r.answers = []string{"The issuing bank", "", "", ""}; return nil },
		refresh: func(r *run) error {
			var sales []struct {
				ID, State, Last4 string
				Cents            int64
			}
			if err := r.ask("/api/sales", &sales); err != nil {
				return err
			}
			copy(r.answers[1:], []string{"", "", ""})
			for _, s := range sales {
				if s.State != "approved" || s.Last4 != "1111" || s.Cents < 10_00 || s.Cents > 49_99 {
					continue
				}
				wrote := 0
				for _, name := range r.names {
					if log, err := os.ReadFile(r.path("logs", name+".log")); err == nil && bytes.Contains(log, []byte(s.ID)) {
						wrote++
					}
				}
				var report struct{ Journal []cardswitch.Entry }
				if err := r.switchReport(&report); err != nil {
					return err
				}
				for _, e := range report.Journal {
					if e.Sale == s.ID {
						copy(r.answers[1:], []string{s.ID, strconv.Itoa(wrote), e.Approval})
					}
				}
				break // newest first
			}
			return nil
		},
	},
	{
		id: "read-a-message", title: "Read a card message", track: lessonTrack, level: "Lesson 2", lesson: true, noSales: true,
		complaint: "Card companies don't send each other sentences. They send **short coded messages**. Learn to read four of them, and you can read most payment problems.",
		questions: []question{
			{
				Title: "Crack the code",
				Read:  "Every message starts with four digits. The second one is the topic: **2** is a sale, **4** takes a sale back, which is called a reversal, and **8** checks the line.",
				More:  "The first digit is the version of the format, and the last says who started. Both are always 0 here. There is also a 1. It only asks for the money, and lesson 7 shows how it is taken later. A 2 does both at once.",
				Do: []string{
					"[[messages]] Each row is one **request**, a question, and the **response** to it.",
					"Compare the two numbers in the column **Type**.",
				},
				Ask: "A sale is asked with 0200. Which type is the answer?",
				Yes: "The third digit does it: 0 asks, and 1 answers. For things that have already happened, 2 tells and 3 confirms.",
			},
			{
				Title: "Find the bank's yes",
				Do: []string{
					"Find the sale of **{amount}**, and click it.",
					"The request and the response stand side by side. Look for what **only the response** has.",
				},
				Ask: "What is the auth ID of the {amount} sale?",
				Yes: "That is field 38. Every piece of information has a number: 2 is the card, 4 the amount, 37 the sale ID, which the trade calls the RRN, and 41 the card terminal.",
			},
			{
				Title: "Was the card really there?",
				Read:  "The customer says: \"A thief **typed in** my card number. I was never there.\"",
				More:  "01 at the start means that the number was typed in, 05 is the chip, 07 is a tap, 81 is an order in a web shop, and 90 is the stripe. The last digit says whether the card terminal can take a PIN.",
				Do: []string{
					"Stay with the same sale. Field **22** of the request says how the card was read.",
				},
				Ask:     "Can the customer be right?",
				Choices: []string{chipThere, "Yes. The number was typed in", "Yes. The stripe was swiped", "The message doesn't say how the card was read"},
				Yes:     "A number can be stolen and typed in. A chip is very hard to copy, so the card itself was in the card terminal.",
			},
			{
				Title: "No, and what now?",
				Do: []string{
					"Find the sale that the bank **refused**, and click it.",
					"Read field **39**, the response code. 00 is yes, and everything else is no.",
				},
				Ask:     "What can this customer do?",
				Choices: []string{rightPIN, otherCard, "Wait a few minutes. The bank can't be reached", "Nothing. The card was reported stolen"},
				Yes:     "The code decides what helps. After a wrong PIN, the same card can pay. With an empty account, only another card helps.",
			},
			{
				Title: "The heartbeat",
				Read:  "Nobody is buying anything, and the two companies still talk.",
				Do: []string{
					"Tick **Show echo tests**, above the list.",
					"Look at how often they come, and how fast the answer is.",
				},
				Ask:     "One day an 0800 gets no answer. What does the payment processor know?",
				Choices: []string{"The last customer was refused", lineDead, "The bank has no money left", "Nothing. It has to wait for the next sale"},
				Yes:     "This is an **echo test**. 0800 asks: are you there? 0810 says yes. When it stays silent, somebody can repair the line before the next customer pays.",
			},
		},
		hints: []string{
			"In a type, only the third digit changes between a request and its response: 0 becomes 1.",
			"The auth ID is in the bank's response, 0210. The request doesn't have one yet, because the bank hasn't decided.",
			"05 at the start of field 22 is the chip, and 01 is a number that was typed in. For the refused sale, ask yourself: would the same card work if the customer did something differently?",
		},
		learned: learned{
			Cause:   "The format is called ISO 8583, and card systems all over the world speak it. The type says what kind of message it is, and numbered fields hold the rest. Field 39, the response code, is the first thing to look at when a sale fails.",
			Work:    "Real networks each have their own thick rulebook, but the bones are the same. If you know type, amount, sale ID, response code and auth ID, you can join the conversation.",
			Study:   "Payments: ISO 8583 types and fields, response codes, how a card was read.",
			Tell:    "Card systems send short coded messages. The first four digits say what it is, like \"sale\" or \"answer\", and a two-digit code says yes, or why not. 00 is yes, and 51 means there isn't enough money.",
			Explain: "What do 0200, 0210, 0420 and 0800 mean, and how can you work it out from the digits?",
			Pro:     "Engineers read the same messages in Wireshark. [[packets]] In the bar at the top, type `card` to see every message, or `card.type == \"0210\" && card.code != \"00\"` to see only the refusals. Click a row, and open Card message in the lower part of the window. You find the fields that you know from here, with the same numbers.",
		},
		happen: func(r *run) error {
			r.amount = between(5100, 9900)
			o, err := r.sell("approve", r.amount)
			if err != nil {
				return err
			}
			card, pin, advice := "decline", "1234", otherCard
			if rand.IntN(2) == 0 {
				card, pin, advice = "bankpin", "9999", rightPIN
			}
			for _, s := range [][2]string{{"bankpin", "1234"}, {card, pin}, {"approve", "1234"}} {
				if _, err := r.sellWithPIN(s[0], s[1], between(200, 4900)); err != nil {
					return err
				}
			}
			r.answers = []string{cardmsg.SaleReply, o.Approval, chipThere, advice, lineDead}
			return nil
		},
	},
	{
		id: "where-the-pin-goes", title: "Where the PIN goes", track: lessonTrack, level: "Lesson 3", lesson: true, noSales: true,
		complaint: "Nobody but the customer may ever know the PIN. So **how can anyone check it**?",
		questions: []question{
			{
				Title: "Which PIN travels?",
				Do: []string{
					"[[till]] Pay **$20.00** with the Everyday card, and **$21.00** with the Bank PIN card. The PIN is 1234.",
					"[[messages]] Open both sales. Only one has an **encrypted PIN**, in field 52.",
				},
				Ask: "What are the last four digits of the card whose PIN travels?",
				Yes: "The Everyday card's own chip checked the PIN, so it never left the shop. The other card can't do that. Its bank has to.",
			},
			{
				Title: "Encrypted, and never the same",
				Do: []string{
					"[[till]] Pay with the Bank PIN card **once more**.",
					"[[messages]] Compare field **52** of the two sales.",
				},
				Ask:     "Same card, same PIN. Is the encrypted PIN the same both times?",
				Choices: []string{"Yes", "No"},
				Yes:     "Random digits are encrypted together with the PIN. So a thief can't even see that it is the same one.",
			},
			{
				Title: "A shared secret",
				Read:  "The bank can only open the PIN with **the same key** that encrypted it. Nobody may say that key aloud. So the two companies compare a short **fingerprint** of it.",
				Do: []string{
					"[[logs]] Type **PIN key** in the Find box.",
				},
				Ask: "What is the fingerprint of the PIN key?",
				Yes: "Both wrote down the same one, so both have the same key. In the trade, this fingerprint is called the key check value.",
			},
			{
				Title: "Three tries",
				Read:  "A PIN has only 10,000 possibilities. What stops a thief from guessing?",
				Do: []string{
					"[[till]] Pay with the Bank PIN card, and type **9999** as the PIN. Do this **three times**.",
					"Pay once more, now with the right PIN, 1234.",
					"[[messages]] Open the newest sale.",
				},
				Ask: "Which response code do you get, even though the PIN is now right?",
				Yes: "75: too many wrong PINs. The bank has blocked the card, so it is no use to go on guessing.",
			},
		},
		hints: []string{
			"Look at the request, 0200, of both sales. Only one of them has a field 52. Field 2 is the card number.",
			"The fingerprint is 6 letters and digits, and it is the same in both logs.",
			"If the last answer is still 55 or 00, the card isn't blocked yet. Type a wrong PIN again until the code changes.",
		},
		learned: learned{
			Cause:   "Either the chip checks the PIN inside the shop, or the bank checks an encrypted copy. Random digits are encrypted with it, so the same PIN never looks the same twice. After three wrong tries the bank blocks the card with code 75.",
			Work:    "In real life the keys live inside sealed machines called HSMs, and PIN pads destroy their keys if someone opens them. No log, screen or person may ever hold a PIN, not even for a minute while fixing a problem.",
			Study:   "Security+: symmetric encryption, salting, hardware security modules, lockout. Payments: online and offline PIN, key check value.",
			Tell:    "My PIN is either checked by the chip in my card, or locked up and sent to my bank. The shop never gets to see it. Anyone who asks me to say my PIN is a thief, even if they say they are from the bank.",
			Explain: "Why does a bank compare a key check value instead of the key itself?",
			Pro:     "Engineers look at the same field in Wireshark. [[packets]] Type `card.pin` in the bar at the top to see only messages with a PIN in them. For the fingerprints, they open the command line. [[terminal]] There, `grep pin_key_check logs/bank.log logs/payment-processor.log` shows both.",
		},
		happen: func(r *run) error {
			key, err := lineValue(r.path("logs", "bank.log"), "pin_key_check")
			r.answers = []string{"4444", "No", key, cardmsg.PINBlocked}
			return err
		},
	},
	{
		id: "no-answer", title: "No answer isn't no", track: lessonTrack, level: "Lesson 4", lesson: true, noSales: true,
		complaint: "The question went out, and **nothing came back**. Did the customer pay? This is the hardest moment in payments.",
		questions: []question{
			{
				Title: "Silence",
				Read:  "The bank took **{amount}**, but its answer got lost on the way back.",
				Do: []string{
					"[[report]] Find the {amount} sale, and click it.",
				},
				Ask:     "How did the {amount} sale end?",
				Choices: []string{"Paid", "Declined", "Reversed", "Waiting to be sent"},
				Yes:     "The shop can't know what happened. If it says \"paid\", it may be wrong. If it says \"try again\", the customer may pay twice. So it takes the sale back.",
			},
			{
				Title: "Undo it",
				Read:  "Taking a sale back is called a **reversal**. The payment processor asks the bank for it, and **keeps asking** until the bank confirms.",
				More:  "The reversal is a message too: 0420, and the bank confirms it with 0430. Its field 90 says which message it undoes.",
				Do: []string{
					"[[logs]] Type **refunded** in the Find box, and open the line.",
				},
				Ask: "How much did the bank give back, in dollars?",
				Yes: "The bank found that it had taken the money, and gave it back.",
			},
			{
				Title: "Sell with no line",
				Read:  "Then the line went down, and the card terminal **sold something anyway**. It saved the sale, and sent it later.",
				Do: []string{
					"[[messages]] Find the message of type **0220**.",
				},
				Ask: "What was the amount of the offline sale, in dollars?",
				Yes: "0220 doesn't ask, it tells the bank what has already happened: the card's chip approved a small sale by itself. Such a message is called an advice. Saving sales and sending them later is called store and forward.",
			},
			{
				Title:   "Who carries the risk?",
				Read:    "The bank only hears of an offline sale **later**, and it can still say no. By then the customer has left with the goods.",
				Ask:     "Who loses the money if the bank says no to an offline sale?",
				Choices: []string{"The shop", "The issuing bank", "The customer"},
				Yes:     "That is why the card terminal has limits: $50 for one sale, and $200 for all that are waiting.",
			},
		},
		hints: []string{
			"In the sales report, click the {amount} sale to see its steps in order.",
			"Look at the line that the bank wrote. The amount is next to \"refunded\". $0.00 means that there was nothing to give back.",
			"0220 is in the column Type, in front of its answer, 0230. The sales report shows the same sale, with the step \"the sale was saved on this card terminal\".",
		},
		learned: learned{
			Cause:   "No answer means \"I don't know\". The safe way out is a reversal, and to keep trying until the bank confirms. Small sales can go on without a line, because the shop has decided how much it is willing to lose.",
			Work:    "Lost answers happen every day. A system that treats silence as \"no\" charges people twice, and one that treats it as \"yes\" gives goods away. Look for how a system handles silence before you trust it.",
			Study:   "Payments: reversals, store and forward, offline approval, floor limits. Security+: resilience, risk acceptance.",
			Tell:    "Sometimes my bank says yes but the shop never hears it. The shop then cancels the sale, and my money comes back. So a payment that shows up and disappears again is usually the system working.",
			Explain: "A payment got no answer. Why is \"just try again\" dangerous?",
			Pro:     "In Wireshark, engineers type `card.type == \"0220\"` to see only the offline sales. [[packets]] On the command line, `grep refunded logs/bank.log` shows what the bank gave back, in cents. [[terminal]]",
		},
		happen: func(r *run) error {
			r.amount = between(5100, 8900)
			if _, err := r.sell("approve", between(500, 4000)); err != nil {
				return err
			}
			if err := r.loseNextReply(); err != nil {
				return err
			}
			o, err := r.sell("approve", r.amount)
			if err != nil {
				return err
			}
			if o.Status != "cancelled" {
				return fmt.Errorf("the sale with the lost answer ended as %s. Start the lesson again", o.Status)
			}
			saved := between(500, 4000)
			if err := r.outage(func() error { _, err := r.sell("approve", saved); return err }); err != nil {
				return err
			}
			r.answers = []string{"Reversed", dollars(r.amount), dollars(saved), "The shop"}
			return nil
		},
	},
	{
		id: "follow-the-money", title: "Follow the money", track: lessonTrack, level: "Lesson 5", lesson: true, noSales: true, needs: withSwitch,
		complaint: "The card terminal says Approved, but **no money has moved yet**. See how it gets from one bank to the other.",
		questions: []question{
			{
				Title:   "When does the money move?",
				Read:    "**Authorization**: the bank says yes, and holds the money. **Clearing**: the shop's side sends the list of finished sales. **Settlement**: the banks pay each other.",
				Ask:     "Which step moves the money between the banks?",
				Choices: []string{"Authorization", "Clearing", "Settlement"},
				Yes:     "Usually one to three days after the sale, and the fees are taken off on the way. Until then, Approved is only a promise.",
			},
			{
				Title:   "Whose card, whose shop?",
				Read:    "We are a bank. Say first whose **card** it is, and then whose **shop**. Our card in our shop is on-us. The card's bank is the **issuer**, and the shop's bank is the **acquirer**.",
				Ask:     "A customer of Harbour Bank pays in our shop. Which kind is it?",
				Choices: []string{cardswitch.OnUs, cardswitch.ThemOnUs, cardswitch.UsOnThem},
				Yes:     "Their card, in our shop. So now Harbour Bank owes us that money.",
			},
			{
				Title: "Read the report",
				Do: []string{
					"[[switch]] Look at the table at the top, in the column **Amount**.",
				},
				Ask: "How much money moved in on-us sales, in dollars?",
				Yes: "On-us money stays in the house. It goes from one of our customers to one of our shops.",
			},
			{
				Title:   "Only the difference",
				Read:    "At the end of the day, **each bank owes the other** something.",
				Ask:     "What do the banks really send?",
				Choices: []string{"Both full amounts", "Only the difference", "One payment for every sale"},
				Yes:     "They owe us for them-on-us, and we owe them for us-on-them. Only the difference moves. That is called net settlement.",
			},
		},
		hints: []string{
			"Authorization asks, clearing lists, settlement pays.",
			"The first word is whose card it is, the last is whose shop. Them on us: their card, in our shop.",
			"In the table of totals, at the top of the switch report, read the on-us row under Amount.",
		},
		learned: learned{
			Cause:   "Authorization, clearing, settlement: ask, list, pay. Between two banks only the difference moves, which is called net settlement. Declined and reversed sales don't count.",
			Work:    "A customer who says \"it was approved, so where is the money?\" is asking about the days between approval and settlement. Finance teams compare the shop's list, the switch's report and the bank statement every day. When they differ, somebody has a case to solve.",
			Study:   "Payments: authorization, clearing, settlement, interchange, reconciliation.",
			Tell:    "Approved only means that my bank is holding the money. The shop gets paid a few days later, when the banks add up everything they owe each other and send the difference.",
			Explain: "What happens to a $20 sale between the card terminal and the day the shop has the money?",
		},
		breakIt: func(r *run) error { return r.useSwitch("") },
		happen: func(r *run) error {
			for _, s := range []struct {
				card      string
				low, high int64
			}{{"approve", 1000, 9000}, {"approve", 1000, 9000}, {"bankpin", 11000, 19000}, {"decline", 3000, 9000}, {"bankpin", 11000, 19000}} {
				if _, err := r.sell(s.card, between(s.low, s.high)); err != nil {
					return err
				}
			}
			if code, _, err := r.harbourShop(between(1000, 9000)); err != nil || code != cardmsg.Approved {
				return fmt.Errorf("a sale in Harbour's shop failed: %s %w", code, err)
			}
			r.answers = []string{"Settlement", cardswitch.ThemOnUs, "", "Only the difference"}
			return nil
		},
		refresh: func(r *run) error {
			var report struct{ Totals map[string]cardswitch.Total }
			if err := r.switchReport(&report); err != nil {
				return err
			}
			r.answers[2] = dollars(report.Totals[cardswitch.OnUs].Cents)
			return nil
		},
	},
	{
		id: "what-a-thief-wants", title: "What a thief wants", track: lessonTrack, level: "Lesson 6", lesson: true, noSales: true,
		complaint: "Now look at a payment **the way a thief does**. What is worth stealing, and where does it pass by?",
		questions: []question{
			{
				Title: "The card number",
				Read:  "With a full card number and a few details, a thief can go shopping. So programs **shouldn't write it down**.",
				More:  "The long number is called the PAN. Its first digits say which bank issued the card, and the last one is a check digit that catches typing mistakes.",
				Do: []string{
					"[[logs]] Open a sale that the payment processor wrote down, and look at its **card**.",
				},
				Ask: "How many digits of the card number does the log keep?",
				Yes: "Four digits are enough to recognise a sale, and worthless to a thief.",
			},
			{
				Title:   "What nobody may keep",
				Read:    "The card industry's rules, called PCI DSS, let a shop store a card number if nobody can read it. **Some things may never be kept**, not even encrypted.",
				Ask:     "A shop wants to keep all of these for refunds. Which one is never allowed?",
				Choices: []string{"The sale ID", "The amount", "The last four digits", "The PIN"},
				Yes:     "The same goes for the security code printed on the card, and for the full data of the stripe or the chip.",
			},
			{
				Title: "Listen in",
				Do: []string{
					"[[connections]] Click each row. You see what **a stranger on the network** can read there.",
				},
				Ask: "On which port can a stranger read card numbers?",
				Yes: "The line from the shop is encrypted, and the line to the bank isn't. In the case \"The auditor's visit\" you prove that, and close it.",
			},
			{
				Title: "Who are you talking to?",
				Read:  "Encryption is worth nothing if you send everything to the thief. So the checkout first asks the other side for its **certificate**, a kind of ID card.",
				Do: []string{
					"[[settings]] Under Payment processor, open **Addresses and files**.",
					"Look for **Signed by**, under its certificate.",
				},
				Ask: "Who signed the payment processor's certificate?",
				Yes: "The checkout knows this signer, and trusts nobody else. It also checks the address and the date.",
			},
		},
		hints: []string{
			"In the log, the dots stand for the digits that are hidden. Count the ones that you can read.",
			"On one port you see odd signs, and on the other one the numbers of a card message. The port is the number after the colon.",
			"The certificate belongs to one name, and was signed by another. The question asks for the one who signed it.",
		},
		learned: learned{
			Cause:   "Thieves want card numbers, PINs and the data on the chip or stripe. The defences are simple to say: don't keep it, don't show it, don't send it in the open, and know who you are sending it to.",
			Work:    "You found a real weakness: the line to the bank is not encrypted. In the drill \"The auditor's visit\" you prove it and close it. Many card thefts don't break any encryption. They find the one place where the data was never protected.",
			Study:   "Security+: data at rest and in transit, certificates, data minimization. Payments: PAN, BIN, sensitive authentication data, PCI DSS.",
			Tell:    "Thieves look for the place where card numbers are kept or sent without protection. Good shops keep as little as they can, hide most of the number, and check who they are talking to before they send anything.",
			Explain: "Which card data may a shop store, which may it never store, and why?",
			Pro:     "In Wireshark, `tcp.port == {company}` shows the line from the shop, and `tcp.port == {bank}` the line to the bank. [[packets]] On the command line, `openssl x509 -in certs/gateway.pem -noout -subject -issuer -enddate` reads the certificate, and `grep '\"card\"' logs/payment-processor.log` shows what the log keeps. [[terminal]]",
		},
		happen: func(r *run) error {
			text, err := os.ReadFile(r.path("certs", "gateway.pem"))
			if err != nil {
				return err
			}
			block, _ := pem.Decode(text)
			if block == nil {
				return fmt.Errorf("certs/gateway.pem holds no certificate")
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return err
			}
			r.answers = []string{"4", "The PIN", strconv.Itoa(r.ports.Bank), cert.Issuer.CommonName}
			return r.normalDay(4)
		},
	},
	{
		id: "one-or-two", title: "One message or two", track: lessonTrack, level: "Lesson 7", lesson: true, noSales: true,
		complaint: "Two customers pay by card, and both see Approved. But one has **paid**, and the other has only **promised to pay**.",
		questions: []question{
			{
				Title: "Pay with one message",
				Do: []string{
					"[[till]] Sell something with the **Bank PIN card**. It is a debit card.",
					"[[messages]] Your sale is at the top. Look at the first number in the column **Type**.",
				},
				Ask: "Which type of message asked for the money?",
				Yes: "0200 asks and takes in one go. The trade calls that single message. Cash machines and debit cards with a PIN often work like this.",
			},
			{
				Title: "Only ask",
				Do: []string{
					"[[till]] Now sell something with the **Everyday card**. It is a credit card.",
					"[[messages]] Look at the type again.",
				},
				Ask: "Which type is it this time?",
				Yes: "0100 only asks. The bank says yes and **holds** the money, so that the customer can't spend it twice. This is an authorization, also called a hold.",
			},
			{
				Title: "Capture it",
				Read:  "Somebody still has to fetch that money. That is called the **capture**. In real life it happens at night. **Here, night comes every 20 seconds.**",
				Do: []string{
					"[[messages]] Wait for a new message with the amount of your Everyday card sale.",
					"Click it, and compare the auth ID, field **38**, with the one of the first message.",
				},
				Ask: "Which type of message captures the money?",
				Yes: "0220 again: it doesn't ask, it tells the bank about something that was already agreed. The auth ID proves it. Asking first and capturing later is called dual message. The PIN doesn't decide which way a card goes: the first digits of its number do.",
			},
			{
				Title:   "Choose the right one",
				Read:    "A guest arrives at a hotel. Nobody knows yet what the guest will take from the minibar.",
				Ask:     "Which way fits the hotel?",
				Choices: []string{paysAtOnce, asksFirst},
				Yes:     "The hotel asks at the start, and captures when it knows the final amount. If the guest never comes, the bank just lets go of the money.",
			},
		},
		hints: []string{
			"The newest message is at the top. The type is the number in front of the arrow.",
			"Be sure that you picked the Everyday card, the one that ends in 1111.",
			"Type the amount of your Everyday card sale in the Find box. After a while there are two messages with it.",
		},
		learned: learned{
			Cause:   "Single message: 0200 asks for the money and takes it. Dual message: 0100 only asks, the bank holds the money, and a second message captures it later. The card terminal says Approved in both cases.",
			Work:    "Many credit card networks work with two messages, and many debit networks with one. It also differs by country: in Europe nearly everything takes two, and in the US and Asia one is common as well. So \"approved\" doesn't always mean \"paid\". Ask which of the two you are looking at before you promise a shop its money, or a customer a refund. Real networks often capture with a file of all the day's sales instead of single messages.",
			Study:   "Payments: single message and dual message systems, authorization, capture, holds, clearing.",
			Tell:    "When I pay by credit card, my bank first only holds the money, and the shop takes it later. That is why a payment can say \"pending\" for a few days. With my debit card and a PIN, the money is often gone at once.",
			Explain: "Two sales are approved. How can you find out which one has really been paid?",
			Pro:     "In Wireshark, `card.type == \"0100\"` shows every sale that only asks. [[packets]] On the command line, `grep 'money captured' logs/bank.log` shows which ones were captured. [[terminal]]",
		},
		breakIt: func(r *run) error { return r.add(companyPart, fmt.Sprintf(collectRule, "two-messages", "20s")) },
		happen: func(r *run) error {
			r.answers = []string{cardmsg.Sale, cardmsg.Hold, cardmsg.SavedSale, asksFirst}
			return nil
		},
	},
	{
		id: "is-it-you", title: "Is it really you?", track: lessonTrack, level: "Lesson 8", lesson: true, noSales: true,
		complaint: "Cards get lost, and numbers get copied. So before a bank pays, it wants to know: **is that really the customer?** There are four ways to find out, and one of them is not to ask.",
		questions: []question{
			{
				Title: "The card and its PIN",
				Read:  "From lesson 3 you know **two ways**: the chip checks the PIN, or the bank does. Either way, a thief needs the card **and** the PIN.",
				Do: []string{
					"[[till]] Sell something for **$15.00** with the Everyday card. Choose **Insert**.",
					"[[messages]] Click your sale. Look for the **PIN check** in field 55.",
				},
				Ask:     "Who made sure that it was you?",
				Choices: []string{"The chip", "The bank", "Nobody"},
				Yes:     "The chip checked the PIN and wrote that down, and signed it. The trade calls this an offline PIN. When the bank checks it, that is an online PIN.",
			},
			{
				Title: "Just a tap",
				Do: []string{
					"[[till]] Sell something for **$15.00** again. This time, choose **Tap**.",
					"[[messages]] Compare it with your first sale: field **22**, and the **PIN check** in field 55.",
				},
				Ask: "With which two digits does field 22 start now?",
				Yes: "07 is a tap, and 05 was the chip in the reader. The chip signed this sale too, so the card was really there. But nobody asked who was holding it.",
			},
			{
				Title: "How far does a tap go?",
				Read:  "Whoever finds your card can tap it. So the bank only takes that risk for **small amounts**.",
				Do: []string{
					"[[till]] Tap for **$150.00**, and read what the screen says.",
				},
				Ask: "Up to how many dollars is a tap enough here?",
				Yes: "Above that, the card goes in and the PIN is typed. The limit is different in every country.",
			},
			{
				Title: "No card at all",
				Read:  "In a web shop, nobody can type a PIN. Anyone who copied your card number could order. So your bank asks **you**, in its own app. This is called **3-D Secure**.",
				Do: []string{
					"[[shop]] Pay with the Everyday card, and press **Yes, it's me** on the phone.",
					"[[messages]] Click your order, and look at field **48**.",
				},
				Ask: "With which two digits does field 48 start?",
				Yes: "05 means: the customer said yes. The proof behind it only fits this one order. 07 would mean that there is no proof.",
			},
			{
				Title:   "Who pays for the thief?",
				Read:    "A thief orders shoes with a copied number. The real customer gets the money back. **Somebody has to pay for the shoes.**",
				Ask:     "The shop had never asked the customer to confirm. Who usually pays?",
				Choices: []string{"The shop", "The issuing bank", "The customer"},
				Yes:     "With a proof, it would usually have been the issuing bank. The idea is the same in a store: whoever skipped the safer way pays. Every card network has its own exceptions.",
			},
		},
		hints: []string{
			"The PIN check is one of the lines that come from the chip. The words below the value say who did it.",
			"The newest message is at the top. For the tap, the screen shows the limit when you go over it.",
			"Field 48 is only there for an order in the web shop. Look at the first two digits of its value.",
		},
		learned: learned{
			Cause:   "Four ways: the chip checks the PIN (offline PIN), the bank checks the PIN (online PIN), nobody checks (a tap for a small amount), or the customer says yes in the bank's app (3-D Secure). The message tells the bank which one it was.",
			Work:    "When a sale is refused or disputed, first find out how the customer was checked. It decides what the bank accepts, and often who carries the loss. A shop that asks more is safer, but some customers give up. So banks let many orders through without a question when they look normal.",
			Study:   "Payments: cardholder verification (CVM), online and offline PIN, contactless limits, 3-D Secure, liability shift. Security+: something you have, something you know, multifactor authentication.",
			Tell:    "For a coffee, my card is enough. For more, my bank wants my PIN. And when I order online, it asks me in its app. If I get such a question and I'm not buying anything, somebody else has my card number, so I press No and call my bank.",
			Explain: "Name the four ways to check a customer, and say for each one what a thief would need.",
			Pro:     "In Wireshark, `card.chip.pin` shows how the chip answered, and `card.confirmed` shows the online orders. [[packets]] On the command line, `grep 'sale answered' logs/bank.log` says for each sale who checked the PIN. [[terminal]]",
		},
		breakIt: func(r *run) error {
			return errors.Join(
				r.openWebShop(),
				r.add(checkoutPart, fmt.Sprintf(shopTap, "100.00")),
				r.add(bankPart, fmt.Sprintf(bankTap+bankOnline, "100.00", "30.00")),
			)
		},
		happen: func(r *run) error {
			r.answers = []string{"The chip", cardmsg.Tapped[:2], "100", cardmsg.Confirmed, "The shop"}
			return nil
		},
	},
}

// outage stops the payment processor while something happens, and waits until
// the card terminal has sent what it saved.
func (r *run) outage(during func() error) error {
	r.stop(companyPart)
	if !until(8*time.Second, func() bool { return !r.online() }) {
		return fmt.Errorf("the card terminal didn't notice the outage")
	}
	if err := during(); err != nil {
		return err
	}
	if err := r.start(companyPart); err != nil {
		return err
	}
	sent := until(15*time.Second, func() bool {
		var status struct {
			Online  bool
			Waiting int64 `json:"waiting_cents"`
		}
		return r.ask("/api/status", &status) == nil && status.Online && status.Waiting == 0
	})
	if !sent {
		return fmt.Errorf("the offline sales weren't sent in time. Start again")
	}
	return nil
}

// lineValue finds the first "name":"value" in a log.
func lineValue(file, name string) (string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	_, rest, found := strings.Cut(string(text), `"`+name+`":"`)
	value, _, ended := strings.Cut(rest, `"`)
	if !found || !ended {
		return "", fmt.Errorf("%s isn't in %s", name, file)
	}
	return value, nil
}
