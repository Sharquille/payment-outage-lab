package drills

// SPOILERS: the beginner lessons and their answers.

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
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

// Nothing is broken in a lesson. The learner reads a little, does something on
// the live system, and answers from what they see.
var lessons = []drill{
	{
		id: "one-sale", title: "One sale, from tap to yes", track: lessonTrack, level: "Lesson 1", lesson: true, noSales: true, needs: withSwitch,
		complaint: "You tap a card and the card terminal says Approved. In that second, four companies talked to each other. Make a sale and follow it through all of them.",
		questions: []question{
			{
				Title:   "Meet the players",
				Read:    "A card payment is a question: can this card pay this much? The shop asks it with its card terminal. (In this lab, the computer behind the terminal is called the checkout.) The payment company carries it for the shop. The switch, which is the card network's computer, reads the card number and finds the right bank. The bank that issued the card knows the customer's money.",
				More:    "Each of them is a real program, and they are all running now.",
				Ask:     "Who decides if the card may pay?",
				Choices: []string{"The checkout", "The payment company", "The switch", "The card's bank"},
			},
			{
				Title: "Make a sale",
				Read:  "Now be the shop, and sell something. The card terminal is the shop's card machine.",
				Do: []string{
					"[[till]]",
					"Type an amount from $10.00 to $49.99. For $12.50, press 1, 2, 5, 0.",
					"Click the Everyday card, type the PIN 1234, and press OK.",
					"[[report]] Your sale is at the top. Click it to see each step, and its sale ID.",
				},
				Ask: "What is the ID of your newest sale?",
			},
			{
				Title: "Follow it",
				Read:  "Every program keeps a log: one line for each thing it did. They all write down the same sale ID, so you can follow one sale through every company.",
				Do: []string{
					"[[terminal]]",
					"Click `../scripts/trace.sh <sale ID> logs/*.log` to copy it. Paste it in the command line, and press Enter.",
					"Look at the PART column. It says which program wrote each line. The payment company's program is called gateway.",
				},
				Ask: "How many different programs wrote about your sale?",
			},
			{
				Title: "The proof",
				Read:  "The bank's yes travels back the same way, with a number that proves it: the auth number. If anyone ever asks \"did the bank really say yes?\", that number is the answer.",
				Do: []string{
					"[[switch]]",
					"Find your sale in the list.",
				},
				Ask: "What is its auth number?",
			},
		},
		hints: []string{
			"The checkout, the payment company and the switch only pass the question on. Who can see how much money the customer has?",
			"The sale ID is 12 letters and digits, at the bottom of the opened sale in the sales report. Use the newest one.",
			"Count the different names under PART. The auth number has 6 digits, in the switch report's own column.",
		},
		learned: learned{
			Cause:   "The checkout asks, the payment company and the switch pass it on, and the card's bank decides. The answer comes back with a response code and an auth number. In the trade, the shop is the merchant, the shop's side is the acquirer, and the card's bank is the issuer.",
			Work:    "Almost every payment problem starts with \"which of these companies said no, or said nothing?\" One ID that follows the sale through every log is how you find out.",
			Study:   "Payments: merchant, acquirer, switch, issuer, authorization.",
			Tell:    "When I tap my card, the shop asks my bank a question through a few middlemen: can this card pay this much? My bank says yes or no in about a second. The yes comes with a number that proves it.",
			Explain: "Name the four companies between a tap and an approval, and say what each one does.",
		},
		breakIt: func(r *run) error { return r.useSwitch("") },
		happen:  func(r *run) error { r.answers = []string{"The card's bank", "", "", ""}; return nil },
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
		complaint: "Card companies don't send each other sentences. They send short coded messages. Learn to read four of them, and you can read most payment problems.",
		questions: []question{
			{
				Title: "The first four digits",
				Read:  "A message starts with a four-digit type. The second digit is the topic: 2 is a sale, 4 takes a sale back, 8 checks the line. The third is what the message does: 0 asks and 1 answers. For things that have already happened, 2 tells and 3 confirms.",
				More:  "The first digit is the version of the format, and the last says who started. Both are always 0 here. Many networks also use 1 as a topic. It only asks if the card is good for the money, and takes it later. Here, 2 does both at once.",
				Do: []string{
					"[[packets]]",
					"Type `card` in the bar at the top of Wireshark, and press Enter. Each row is now one message between the payment company and the bank.",
				},
				Ask: "A sale is asked with 0200. Which type is the answer?",
			},
			{
				Title: "Open one",
				Read:  "Every piece of information in a message has a numbered field: 2 is the card number, 4 the amount, 37 the sale ID, 41 the card terminal. The auth number is field 38.",
				Do: []string{
					"Type `card.amount == \"{amount}\"` in Wireshark. You see the question and its answer.",
					"Click the answer.",
					"In the lower part of the window, open Card message.",
				},
				Ask: "What is the auth number in the answer to the {amount} sale?",
			},
			{
				Title: "Where, and how",
				Read:  "The question says more than the answer. Field 22 is how the card was read. It starts with 05 for a chip, 07 for contactless, 90 for the stripe, and 01 if somebody typed the number in. The last digit says whether the card terminal can take a PIN.",
				More:  "Fields 42 and 43 are the shop, 18 is the kind of shop, and 55 holds what the chip said, with the amount that the card signed.",
				Do: []string{
					"Click the question, 0200, and open Card message.",
					"Find field 22.",
				},
				Ask: "Which three digits are in field 22?",
			},
			{
				Title: "Yes, no, and why",
				Read:  "Field 39 is the response code. 00 means yes. Anything else means no, and says why.",
				Do: []string{
					"Type `card.type == \"0210\" && card.code != \"00\"` to see only the refusals.",
					"Read the response code.",
				},
				Ask: "One sale was refused. What was its response code?",
			},
			{
				Title: "The heartbeat",
				Read:  "When nobody is buying, the payment company still asks the bank \"are you there?\" with an 0800. If no answer comes, it knows the line is dead before the next customer does.",
				Do: []string{
					"Type `card.type == \"0800\"` and click one.",
					"Type `card` again. Your message is still selected. Look at the one after it.",
				},
				Ask: "Which type is the bank's answer to 0800?",
			},
		},
		hints: []string{
			"In a type, only the third digit changes between a question and its answer: 0 becomes 1.",
			"Check that you clicked the answer, 0210. The question has no auth number yet.",
			"The Info column at the right shows the code and its meaning in words.",
		},
		learned: learned{
			Cause:   "The format is called ISO 8583, and card systems all over the world speak it. The type says what kind of message it is, and numbered fields hold the rest. Field 39, the response code, is the first thing to look at when a sale fails.",
			Work:    "Real networks each have their own thick rulebook, but the bones are the same. If you know type, amount, sale ID, response code and auth number, you can join the conversation.",
			Study:   "Payments: ISO 8583 types and fields, response codes. CCNA: reading a protocol in Wireshark.",
			Tell:    "Card systems send short coded messages. The first four digits say what it is, like \"sale\" or \"answer\", and a two-digit code says yes, or why not. 00 is yes, and 51 means there isn't enough money.",
			Explain: "What do 0200, 0210, 0420 and 0800 mean, and how can you work it out from the digits?",
		},
		happen: func(r *run) error {
			r.amount = between(5100, 9900)
			o, err := r.sell("approve", r.amount)
			if err != nil {
				return err
			}
			card, pin, code := "decline", "1234", cardmsg.InsufficientFunds
			if rand.IntN(2) == 0 {
				card, pin, code = "bankpin", "9999", cardmsg.WrongPIN
			}
			for _, s := range [][2]string{{"bankpin", "1234"}, {card, pin}, {"approve", "1234"}} {
				if _, err := r.sellWithPIN(s[0], s[1], between(200, 4900)); err != nil {
					return err
				}
			}
			r.answers = []string{cardmsg.SaleReply, o.Approval, cardmsg.ChipRead, code, cardmsg.LineCheckReply}
			return nil
		},
	},
	{
		id: "where-the-pin-goes", title: "Where the PIN goes", track: lessonTrack, level: "Lesson 3", lesson: true, noSales: true,
		complaint: "The PIN is the one thing in a payment that nobody but the customer may ever know. So how can anyone check it?",
		questions: []question{
			{
				Title: "Two ways to check",
				Read:  "Some cards check the PIN themselves: the checkout hands it to the chip, and the chip says yes or no. The PIN never leaves the shop. With other cards the bank checks it, so it has to travel.",
				Do: []string{
					"[[till]] Pay $20.00 with the Everyday card, and $21.00 with the Bank PIN card. The PIN is 1234.",
					"[[packets]]",
					"Type `card.pin` to see only messages with a PIN in them.",
				},
				Ask: "What are the last four digits of the card whose PIN travels?",
			},
			{
				Title: "Locked, and never the same",
				Read:  "The PIN is encrypted together with the card number.",
				Do: []string{
					"In Wireshark, click that sale, open Card message, and look at Locked PIN.",
					"[[till]] Pay with the Bank PIN card once more.",
					"[[packets]] The recording is a copy, so open it again after a new sale.",
					"Compare the two locked PINs.",
				},
				Ask:     "Same card, same PIN. Is the locked PIN the same both times?",
				Choices: []string{"Yes", "No"},
			},
			{
				Title: "A shared secret",
				Read:  "To open the PIN, the bank needs the same key that the payment company used to lock it. Nobody may see or say that key. To check that both have the same one, they compare a short fingerprint of it, called the key check value.",
				Do: []string{
					"[[terminal]]",
					"Type `grep pin_key_check logs/bank.log logs/payment-company.log`",
				},
				Ask: "What is the fingerprint of the PIN key?",
			},
			{
				Title: "Three tries",
				Read:  "A PIN has only 10,000 possibilities, so a thief must not be allowed to keep guessing.",
				Do: []string{
					"[[till]] Pay with the Bank PIN card, and type 9999 as the PIN. Do this three times. Each time the bank answers 55, wrong PIN.",
					"Pay once more, now with the right PIN, 1234.",
					"[[packets]]",
					"Type `card.type == \"0210\"` and look at the newest answer, at the bottom.",
				},
				Ask: "Which response code do you get, even though the PIN is now right?",
			},
		},
		hints: []string{
			"The recording is a copy from the moment you pressed the button. After a new sale, open it again.",
			"The fingerprint is 6 letters and digits, and it is the same in both logs.",
			"If the last answer is still 55 or 00, the card isn't blocked yet. Type a wrong PIN again until the code changes.",
		},
		learned: learned{
			Cause:   "Either the chip checks the PIN inside the shop, or the bank checks a locked copy. Random digits are locked in with it, so the same PIN never looks the same twice. After three wrong tries the bank blocks the card with code 75.",
			Work:    "In real life the keys live inside sealed machines called HSMs, and PIN pads destroy their keys if someone opens them. No log, screen or person may ever hold a PIN, not even for a minute while fixing a problem.",
			Study:   "Security+: symmetric encryption, salting, hardware security modules, lockout. Payments: online and offline PIN, key check value.",
			Tell:    "My PIN is either checked by the chip in my card, or locked up and sent to my bank. The shop never gets to see it. Anyone who asks me to say my PIN is a thief, even if they say they are from the bank.",
			Explain: "Why does a bank compare a key check value instead of the key itself?",
		},
		happen: func(r *run) error {
			key, err := lineValue(r.path("logs", "bank.log"), "pin_key_check")
			r.answers = []string{"4444", "No", key, cardmsg.PINBlocked}
			return err
		},
	},
	{
		id: "no-answer", title: "No answer isn't no", track: lessonTrack, level: "Lesson 4", lesson: true, noSales: true,
		complaint: "The question went out, and nothing came back. Did the customer pay? This is the hardest moment in payments. Two things went wrong a minute ago. See how the system got out of both.",
		questions: []question{
			{
				Title: "Silence",
				Read:  "The bank took {amount}, but its answer was lost on the way. The shop knows nothing. If it says \"paid\", it may be wrong. If it says \"try again\", the customer may pay twice.",
				Do: []string{
					"[[report]]",
					"Find the {amount} sale and click it.",
				},
				Ask:     "How did it end?",
				Choices: []string{"Paid", "Declined", "Cancelled", "Waiting to be sent"},
			},
			{
				Title: "Undo it",
				Read:  "When there is no answer, the payment company sends a cancel (0420, called a reversal), and keeps sending it until the bank confirms with 0430. If the bank had taken money, it gives it back.",
				More:  "Field 90 of the cancel says which message it undoes: its type, trace number and time.",
				Do: []string{
					"[[terminal]]",
					"Type `grep refunded logs/bank.log`. It shows how much the bank gave back, in cents.",
				},
				Ask: "How many cents did the bank give back?",
			},
			{
				Title: "Selling with no line",
				Read:  "Then the line was down for a few seconds, and the card terminal sold something anyway. The card's chip approved a small sale by itself. The card terminal locked the sale, saved it on its disk, and sent it when the line came back. Saved sales have their own type, 0220.",
				Do: []string{
					"[[packets]]",
					"Type `card.type == \"0220\"`",
				},
				Ask: "What was the amount of the saved sale, in dollars?",
			},
			{
				Title:   "Who carries the risk?",
				Read:    "The bank only sees a saved sale later, and it can still say no, for example because the account is empty. By then the customer has left with the goods. That is why the card terminal has limits: $50 for one sale, and $200 for all that are waiting.",
				Ask:     "Who loses the money if the bank says no to a saved sale?",
				Choices: []string{"The shop", "The card's bank", "The customer"},
			},
		},
		hints: []string{
			"In the sales report, click the {amount} sale to see its steps in order.",
			"In the bank's log, look for the number after \"refunded\". A 0 means there was nothing to give back.",
			"In Wireshark, the Info column shows the amount of the 0220. The sales report shows the same sale, with the step \"the sale was saved on this card terminal\".",
		},
		learned: learned{
			Cause:   "No answer means \"I don't know\". The safe way out is to cancel, and to keep trying until the bank confirms. Small sales can go on without a line, because the shop has decided how much it is willing to lose.",
			Work:    "Lost answers happen every day. A system that treats silence as \"no\" charges people twice, and one that treats it as \"yes\" gives goods away. Look for how a system handles silence before you trust it.",
			Study:   "Payments: reversals, offline approval, floor limits. Security+: resilience, risk acceptance.",
			Tell:    "Sometimes my bank says yes but the shop never hears it. The shop then cancels the sale, and my money comes back. So a payment that shows up and disappears again is usually the system working.",
			Explain: "A payment got no answer. Why is \"just try again\" dangerous?",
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
			r.answers = []string{"Cancelled", strconv.FormatInt(r.amount, 10), dollars(saved), "The shop"}
			return nil
		},
	},
	{
		id: "follow-the-money", title: "Follow the money", track: lessonTrack, level: "Lesson 5", lesson: true, noSales: true, needs: withSwitch,
		complaint: "The card terminal says Approved, but no money has moved yet. See how it really gets from one bank to another.",
		questions: []question{
			{
				Title:   "Approved is a promise",
				Read:    "When a bank approves a sale, it only sets the money aside. That is authorization. Later, often the same night, the shop's side sends a list of its finished sales. That is clearing. Then the banks pay each other, usually one to three days after the sale. That is settlement, and fees are taken on the way.",
				Ask:     "Which step moves the money between the banks?",
				Choices: []string{"Authorization", "Clearing", "Settlement"},
			},
			{
				Title:   "Whose card, whose shop?",
				Read:    "We are a bank. Our shops take everyone's cards, and our cards are used in everyone's shops. If the shop and the card are both ours, the sale is on-us, and the money stays in the house. If their card pays in our shop, it is them-on-us. If our card pays in their shop, it is us-on-them.",
				Ask:     "A customer of Harbour Bank pays in our shop. Which kind is it?",
				Choices: []string{cardswitch.OnUs, cardswitch.ThemOnUs, cardswitch.UsOnThem},
			},
			{
				Title: "Read the report",
				Read:  "The switch sees every sale that passes between the banks, so it can add them up.",
				Do: []string{
					"[[switch]]",
					"Look at the table at the top.",
				},
				Ask: "How much money moved in on-us sales, in dollars?",
			},
			{
				Title:   "Only the difference",
				Read:    "At the end of the day each bank owes the other something: they owe us for them-on-us, and we owe them for us-on-them. Sending both amounts would be a waste.",
				Ask:     "What do the banks really send?",
				Choices: []string{"Both full amounts", "Only the difference", "One payment for every sale"},
			},
		},
		hints: []string{
			"Authorization asks, clearing lists, settlement pays.",
			"The first word is whose card it is, the last is whose shop. Them on us: their card, in our shop.",
			"In the first table of the switch report, read the on-us row under Money moved.",
		},
		learned: learned{
			Cause:   "Authorization, clearing, settlement: ask, list, pay. Between two banks only the difference moves, which is called net settlement. Refused and cancelled sales don't count.",
			Work:    "A customer who says \"it was approved, so where is the money?\" is asking about the days between approval and settlement. Finance teams compare the shop's list, the switch's report and the bank statement every day. When they differ, somebody has a case to solve.",
			Study:   "Payments: authorization, clearing, settlement, interchange, reconciliation.",
			Tell:    "Approved only means my bank has set the money aside. The shop gets paid a few days later, when the banks add up everything they owe each other and send the difference.",
			Explain: "What happens to a $20 sale between the tap and the day the shop has the money?",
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
		complaint: "You know how a payment works. Now look at it the way a thief does: what is worth stealing, and where does it pass by?",
		questions: []question{
			{
				Title: "The card number",
				Read:  "The long number on a card is called the PAN. Its first digits say which bank issued it, and the last one is a check digit that catches typing mistakes. With a PAN and a few more details, a thief can go shopping. So programs shouldn't show it.",
				Do: []string{
					"[[terminal]]",
					"Type `grep '\"card\"' logs/payment-company.log` to see what ours write down.",
				},
				Ask: "How many digits of the card number does the log keep?",
			},
			{
				Title:   "What nobody may keep",
				Read:    "The card industry has its own security rules, called PCI DSS. They allow a card number to be stored if it is made unreadable. But some things may not be kept at all once the bank has answered, not even encrypted: the PIN, the short security code printed on the card, and the full data from the magnetic stripe, or the same data from the chip.",
				Ask:     "A shop wants to keep all of these for refunds. Which one is never allowed?",
				Choices: []string{"The sale ID", "The amount", "The last four digits", "The PIN"},
			},
			{
				Title: "Two lines, two views",
				Read:  "A recording shows what a stranger on the network would see. Look at two lines: from the shop to the payment company, and from there to the bank.",
				Do: []string{
					"[[packets]]",
					"Type `tcp.port == {company}` for the line from the shop. Click a few packets with data in them.",
					"Type `tcp.port == {bank}` for the line to the bank, and do the same.",
				},
				Ask: "On which port can a stranger read card numbers?",
			},
			{
				Title: "Who are you talking to?",
				Read:  "Encryption is worth nothing if you encrypt everything and send it to the thief. So before the checkout sends a card, it asks the other side for its certificate, a kind of ID card. It checks who signed it, what address it is for, and whether it has run out.",
				Do: []string{
					"[[terminal]]",
					"Type `openssl x509 -in certs/gateway.pem -noout -subject -issuer -enddate` to read it yourself.",
				},
				Ask: "What is the name after \"issuer=CN\"?",
			},
		},
		hints: []string{
			"In the log, look at what follows \"card\". The dots stand for the digits that are hidden.",
			"Port {company} shows TLSv1.3 and Application Data, which you can't read. What does the other port show in the Info column?",
			"The subject is who the certificate belongs to. The issuer is who signed it, and that is who the checkout trusts.",
		},
		learned: learned{
			Cause:   "Thieves want card numbers, PINs and the data on the chip or stripe. The defences are simple to say: don't keep it, don't show it, don't send it in the open, and know who you are sending it to.",
			Work:    "You found a real weakness: the line to the bank is not encrypted. In the drill \"The auditor's visit\" you prove it and close it. Many card thefts don't break any encryption. They find the one place where the data was never protected.",
			Study:   "Security+: data at rest and in transit, certificates, data minimization. Payments: PAN, BIN, sensitive authentication data, PCI DSS.",
			Tell:    "Thieves look for the place where card numbers are kept or sent without protection. Good shops keep as little as they can, hide most of the number, and check who they are talking to before they send anything.",
			Explain: "Which card data may a shop store, which may it never store, and why?",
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
}

// outage stops the payment company while something happens, and waits until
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
		return fmt.Errorf("the saved sales weren't sent in time. Start again")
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
