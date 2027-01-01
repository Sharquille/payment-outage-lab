package drills

// SPOILERS: this file holds every fault and every answer. Do the drills first.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
)

type drill struct {
	id, title    string // neither gives the fault away
	track, level string
	complaint    string // "{amount}" is filled in by happen
	questions    []question
	hints        []string
	needs        []string // parts to run; three if empty
	noSales      bool     // test sales would change the evidence
	lesson       bool     // nothing is broken
	counted      bool     // a check says how many answers are right, not which
	network      bool     // needs the routers, so it is only offered in EVE-NG
	learned      learned

	breakIt func(*run) error   // before the programs start
	happen  func(*run) error   // once they are running
	refresh func(*run) error   // works out answers that the learner's own sales can change
	fixed   func(*run) finding // looks for the cause; nil if the test sales show it
}

// question is answered from the evidence. Some have something to read first.
type question struct {
	Title   string   `json:"title"`
	Read    string   `json:"read,omitempty"` // short: the explanation comes after the answer, in Yes
	More    string   `json:"more,omitempty"` // good to know, but not needed for the answer
	Do      []string `json:"do,omitempty"`   // one action each. [[till]] and the like are buttons, see board.js
	Ask     string   `json:"ask"`
	Choices []string `json:"choices,omitempty"`

	Yes string `json:"-"` // why the answer is right. The page only gets it with a right answer
}

// learned is shown once a drill is solved.
type learned struct {
	Cause   string `json:"cause"`
	Work    string `json:"work"`    // how it is handled in a real job
	Study   string `json:"study"`   // where it fits in the certificates
	Tell    string `json:"tell"`    // what the learner could write to the store
	Explain string `json:"explain"` // a question to answer out loud

	Pro string `json:"pro,omitempty"` // the same with Wireshark or the command line, if the page did that work
}

// finding is one line of a check.
type finding struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// run is a drill in progress.
type run struct {
	*lab
	amount  int64
	facts   map[string]string // more words to fill in, like {amount}
	answers []string
	robber  *robber
	relay   *relay
}

func dollars(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }
func between(low, high int64) int64 {
	return low + rand.Int64N(high-low+1)
}

// normalDay makes a few ordinary sales, so the evidence has to be searched for.
func (r *run) normalDay(n int) error {
	for range n {
		card, pin := "approve", "1234"
		switch rand.IntN(6) {
		case 0, 1:
			card = "bankpin"
		case 2:
			card = "decline"
		}
		if _, err := r.sellWithPIN(card, pin, between(200, 4900)); err != nil {
			return err
		}
	}
	return nil
}

var all = slices.Concat(lessons, declineCases, customerCases, hostCases, networkDrills, webDrills, settingsDrills, switchDrills, networkCases, shiftDrills)

var networkDrills = []drill{
	{
		id: "all-cards-offline", title: "No card reaches the bank", track: "Networks and servers", level: "Easy",
		complaint: "We just opened, and **no card gets through to the bank**. The card terminal has a red light and only takes small amounts. Your people changed some settings last night. Is it that?",
		questions: []question{
			{
				Title: "Find the broken link",
				Do: []string{
					"[[till]] Try to sell something for **$60.00**.",
					"[[connections]] One company calls, and somebody says no. The **port** is the number after the colon.",
				},
				Ask: "Which port refuses the connection?",
				Yes: "Refused means: the computer is there, but nobody listens on that port. That is why the no came at once.",
			},
		},
		hints: []string{
			"Work along the path: shop, payment processor, bank. All three programs are running, so look at the lines between them.",
			"Open Connections. The row that says Refused is the payment processor, trying to call the bank. It calls the wrong door.",
			"Which door is the right one? When the bank started, it wrote down on which port it listens. Type listening in the Find box in Logs.",
			"Compare that port with the one that the payment processor calls. In Settings, it is under Payment processor, in Addresses and files.",
			"Correct only the port, the number after the colon, and press Save and restart.",
		},
		learned: learned{
			Cause:   "The payment processor was calling the bank on the wrong port. The computer answered every SYN with a reset: \"nothing is listening here\".",
			Work:    "\"Connection refused\" usually means that you reached the computer, but no program is listening there. \"Timed out\" usually means that something on the way dropped you. A firewall can cause either one, so check before you blame anyone. Telling them apart in the first minute decides who you call. After any change, test a real sale before going home.",
			Study:   "CCNA: TCP three-way handshake, ports. Security+: change management.",
			Tell:    "Cards were not reaching the bank since last night because of a wrong setting on our side. It is fixed, and a test sale went through at the card terminal. Sales the card terminal saved overnight have been sent, so please check your report for any marked \"not paid\".",
			Explain: "What is the difference between \"connection refused\" and \"timed out\", and what would you check for each?",
			Pro:     "In Wireshark, `tcp.flags.reset == 1` shows every connection that was refused. [[packets]] On the command line, `tail logs/payment-processor.log` shows the same complaint in the program's own words, and `grep listening logs/bank.log` the port that the bank really uses. [[terminal]]",
		},
		breakIt: func(r *run) error {
			// A port next to the right one, with nothing on it.
			r.answers = []string{strconv.Itoa(r.ports.Stranger)}
			return r.set(companyPart, "bank", net.JoinHostPort(r.place.host("bank"), strconv.Itoa(r.ports.Stranger)))
		},
	},
	{
		id: "bank-running-no-answer", title: "\"It's not us\"", track: "Networks and servers", level: "Medium",
		complaint: "Cards worked all morning, and then every answer stopped. The bank says: \"**Our server is up, the program is running and the port is open. It's not us.**\" Can you find out if that's true?",
		questions: []question{
			{
				Title: "Test their claim",
				Do: []string{
					"[[connections]] Look at the newest call to the bank, and click it.",
				},
				Ask:     "How far does the payment processor get?",
				Choices: []string{"The bank's computer can't be reached", "The port is closed", "The port opens, but nobody answers"},
				Yes:     "The port opens, so that part is true. But the computer opens it for the program. It only proves that the computer is on.",
			},
			{
				Title: "Ask: are you there?",
				Do: []string{
					"[[messages]] Tick **Show echo tests**.",
					"Look at the newest rows. Which question is still waiting?",
				},
				Ask: "Which type of message gets no answer now?",
				Yes: "0800 is the echo test: are you there? A healthy bank answers with 0810 within a moment.",
			},
		},
		hints: []string{
			"An open port only proves that the computer answers. Somebody still has to read the message and reply.",
			"0800 means \"are you there?\" and 0810 means \"yes\". Look for an 0800 with no answer behind it.",
			"Compare the last lines of both companies in Logs, and look at the clock. One of them stopped writing.",
			"The bank's program is there, but it does nothing. It is frozen. Nothing in its settings is wrong.",
			"In Settings, press Save and restart under Bank, without a change. In a real job, save the evidence first: once it restarts, the frozen program is gone.",
		},
		learned: learned{
			Cause:   "The bank's program was frozen. The operating system still opened connections and confirmed every packet for it, so the port looked healthy.",
			Work:    "\"The port is open\" doesn't mean \"the service works\". That is why card networks send 0800 messages all day, and why good monitoring makes a test sale instead of only checking a port.",
			Study:   "CCNA: the transport layer against the application layer. Security+: monitoring, availability.",
			Tell:    "Card sales stopped because the bank's system froze while still looking healthy. We proved it with a recording of the traffic, and the bank restarted it. Cards work again, and we have asked the bank for the cause.",
			Explain: "A supplier says their server is up, but you get no answers. How do you prove where the fault is?",
			Pro:     "On the command line, `{on-payment-processor}nc -vz {bank-host} {bank}` tests the port, and `{bank-state}` shows the state of the program. A T in the second column means frozen. [[terminal]] In Wireshark, `card` shows the questions that never got an answer. [[packets]]",
		},
		happen: func(r *run) error {
			if err := r.normalDay(4); err != nil {
				return err
			}
			r.answers = []string{"The port opens, but nobody answers", cardmsg.LineCheck}
			return r.freeze(bankPart)
		},
	},
	{
		id: "nothing-changed", title: "Nobody changed anything", track: "Networks and servers", level: "Medium",
		complaint: "Since midnight, every card is refused or only saved for later. **We haven't touched anything**, and the bank says that its side is quiet but healthy. I have customers walking out!",
		questions: []question{
			{
				Title: "How far does a sale get?",
				Do: []string{
					"[[till]] Try to sell something for **$60.00**.",
					"[[connections]] Click the newest call to port **{company}**. That is the payment processor.",
				},
				Ask:     "What happens between the shop and the payment processor?",
				Choices: []string{"The payment processor can't be reached", "The payment processor hangs up", "The shop itself breaks it off"},
				Yes:     "The shop saw something during the greeting that it didn't trust. It stopped before it sent any card.",
			},
			{
				Title: "What didn't it trust?",
				Do: []string{
					"[[logs]] Read what the **checkout** wrote down. That is the computer behind the card terminal.",
				},
				Ask:     "What is wrong with the payment processor's certificate?",
				Choices: []string{"It has run out", "It is for another address", "Nobody knows who signed it"},
				Yes:     "It ran out at midnight. That is why nothing changed, and still everything broke.",
			},
		},
		hints: []string{
			"The bank is healthy, so look at the step before it. In Connections, click the newest call from the shop to the payment processor.",
			"The checkout says in its own words why it hung up. In Logs, open one of its newest lines, and read the reason.",
			"In Settings, three certificates are listed under Payment processor, in Addresses and files. For each one you see what it was made for, and when it runs out.",
			"One is out of date and one is for another address. Check both the date and the address before choosing. The payment processor's address is {company-host}.",
			"Choose the right one, and press Save and restart. Its key stays the same.",
		},
		learned: learned{
			Cause:   "The payment processor's certificate ran out at midnight. The checkout did the right thing by refusing to send card data to it.",
			Work:    "Expired certificates cause famous outages because nothing changed, except the date. Teams keep a list of certificates with alerts at 30 and 7 days. Never \"fix\" it by turning off the certificate check: then anyone could pose as the payment processor.",
			Study:   "Security+: certificates, public key infrastructure, subject alternative name (the addresses that a certificate is made for). CCNA: HTTPS and TLS.",
			Tell:    "The payment processor's security certificate ran out at midnight, so your card terminal correctly refused to send card data. We installed the new one and test sales work. We are adding a reminder so this can't catch us again.",
			Explain: "Why is it dangerous to switch off certificate checking to get the shop selling again?",
			Pro:     "On the command line, `openssl x509 -in certs/gateway-a.pem -noout -text` shows all that is in a certificate. [[terminal]] In Wireshark, `tcp.port == {company}` shows how the connection opens, and how one side hangs up. [[packets]] Opened with the checkout's keys, the recording even shows the alert that it sent.",
		},
		breakIt: func(r *run) error {
			// Neutral names: the learner has to look inside.
			names := []string{"certs/gateway-a.pem", "certs/gateway-b.pem", "certs/gateway-c.pem"}
			rand.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
			for i, old := range []string{"certs/gateway-expired.pem", "certs/gateway-other-name.pem", "certs/gateway.pem"} {
				if err := os.Rename(r.path(old), r.path(names[i])); err != nil {
					return err
				}
			}
			r.answers = []string{"The shop itself breaks it off", "It has run out"}
			return r.set(companyPart, "cert", names[0])
		},
	},
	{
		id: "one-kind-of-card", title: "Only some cards fail", track: "Payments", level: "Medium",
		complaint: "Some customers get \"**security violation**\", and others pay with no trouble. It's been like this since the bank renewed its settings this week. I can't see what those people have in common.",
		questions: []question{
			{
				Title: "Find the pattern",
				Do: []string{
					"[[till]] Sell something with **each of the three cards**. The PIN is 1234.",
				},
				Ask:     "Which card fails the security check?",
				Choices: []string{"Everyday card", "Bank PIN card", "Empty card"},
				Yes:     "Only the bank can check this card's PIN. So its PIN travels to the bank, encrypted with a key.",
			},
			{
				Title: "Compare the keys",
				Read:  "Nobody may see the key itself. So both companies write down a short **fingerprint** of it when they start.",
				Do: []string{
					"[[logs]] Type **PIN key** in the Find box.",
				},
				Ask:     "Do the payment processor and the bank have the same key?",
				Choices: []string{"Yes", "No"},
				Yes:     "So the bank couldn't open the PIN, and it couldn't trust the message: code 63. The other cards never use this key.",
			},
		},
		hints: []string{
			"Find the pattern first. Which card fails, and what does the wallet say about it?",
			"Code 63 means that the bank couldn't trust what it received. In Messages, open a refused sale. It has something that the others don't: an encrypted PIN, in field 52.",
			"The PIN is encrypted with a key that the payment processor and the bank share. In Logs, find PIN key, and compare the newest line of each.",
			"The bank renewed its settings this week, and it has more than one file with keys. In Settings, look under Bank, in Addresses and files. Each file shows the fingerprint of its key.",
			"Choose the file whose fingerprint is the same as the payment processor's, and press Save and restart.",
		},
		learned: learned{
			Cause:   "The bank was using an old PIN key. It couldn't open the PINs that the payment processor had encrypted with the new one. Cards that check their own PIN never use that key.",
			Work:    "Key changes are planned by both companies together, with two people each holding part of the key. They compare the key check value on the phone before going live. \"Only one kind of card fails\" is one of the best clues in payments.",
			Study:   "Security+: symmetric keys, key management, hardware security modules.",
			Tell:    "Only cards whose PIN is checked by the bank were refused. The customers did nothing wrong, and nothing was stolen. The bank was using an old key, which is now corrected, so those customers can try again.",
			Explain: "Why do some cards keep working when the PIN key is wrong?",
			Pro:     "On the command line, `grep pin_key_check logs/bank.log logs/payment-processor.log` shows both fingerprints, and `ls certs` the files that the bank has. [[terminal]] In Wireshark, `card.pin` shows only the messages with an encrypted PIN. [[packets]]",
		},
		breakIt: func(r *run) error {
			// The old file is the right one with another PIN key.
			settings := map[string]json.RawMessage{}
			text, err := os.ReadFile(r.path("certs", "bank.json"))
			if err != nil {
				return err
			}
			if err := json.Unmarshal(text, &settings); err != nil {
				return err
			}
			old := make([]byte, 32)
			for i := range old {
				old[i] = byte(rand.IntN(256))
			}
			if settings["pin_key"], err = json.Marshal(old); err != nil {
				return err
			}
			if text, err = json.Marshal(settings); err != nil {
				return err
			}
			if err := os.WriteFile(r.path("certs", "bank-2025.json"), text, 0o600); err != nil {
				return err
			}
			r.answers = []string{"Bank PIN card", "No"}
			return r.set(bankPart, "settings", "certs/bank-2025.json")
		},
	},
	{
		id: "where-is-my-money", title: "Where is my money?", track: "Payments", level: "Medium",
		complaint: "Look at my bank app: **{amount}, taken by your store**. But your machine said \"Cancelled\", so I left without my groceries. Did you keep my money?",
		questions: []question{
			{
				Title: "Find her sale",
				Do: []string{
					"[[report]] Find the **{amount}** sale, and click it to see its steps.",
				},
				Ask: "What is the sale's ID?",
				Yes: "The shop reversed it, because no answer came. Now find out what the bank did.",
			},
			{
				Title: "Who has the money?",
				Do: []string{
					"[[messages]] Type the sale ID in the Find box, and open every row that you see.",
					"[[logs]] Do the same there. Did the bank take the money, and did it **give it back**?",
				},
				Ask: "Which type of message asked the bank to give the money back? Give its 4 digits.",
				Yes: "0420 takes a sale back, and the bank confirmed it with 0430. The money is on its way to her, but her app may need a few days to show it.",
			},
		},
		hints: []string{
			"Find the sale in the sales report by its amount. Open it, and note the 12-character sale ID.",
			"Type that ID in the Find box in Messages. There are two rows. Did the bank ever answer the first one?",
			"The first digits tell you what a message does: 02 is a sale, 04 takes one back, 08 checks the line.",
			"The task asks for the message that was sent, not for the bank's response to it.",
		},
		learned: learned{
			Cause:   "The bank took the money, but its answer was lost on the way. The checkout didn't guess: it saved a reversal (0420) and kept sending it until the bank confirmed with 0430 and gave the money back.",
			Work:    "This is one of the most common payment complaints. No answer means \"I don't know\", never \"no\". Support finds the sale ID, looks for the reversal, and tells the customer when the money will show. If there is no reversal, that is a real loss to put right.",
			Study:   "Payments: ISO 8583 message types, reversals. Security+: logs as evidence.",
			Tell:    "Your bank took the payment, but its answer never reached our card terminal, so our system cancelled the sale four seconds later. Your bank confirmed the refund. It may take a few days to show, and here is the sale ID to quote if it doesn't.",
			Explain: "A customer was charged but the card terminal showed no answer. Walk through how you find out who has the money.",
			Pro:     "On the command line, `../scripts/trace.sh <sale ID> logs/*.log` follows one sale through every log, in order of time. [[terminal]] In Wireshark, `card.sale == \"<sale ID>\"` shows its messages. [[packets]]",
		},
		happen: func(r *run) error {
			if err := r.normalDay(3); err != nil {
				return err
			}
			r.amount = between(5100, 8900) // no ordinary sale is this large
			if err := r.loseNextReply(); err != nil {
				return err
			}
			o, err := r.sell("approve", r.amount)
			if err != nil {
				return err
			}
			if lines, _ := r.bankLog(o.ID); !slices.ContainsFunc(lines, func(b bankLine) bool { return b.Refunded == r.amount }) {
				return fmt.Errorf("the bank didn't give sale %s back. Start the drill again", o.ID)
			}
			r.answers = []string{o.ID, cardmsg.Cancel}
			return r.normalDay(3)
		},
	},
	{
		id: "books-do-not-match", title: "The books don't match", track: "Payments", level: "Hard",
		complaint: "The internet was down for a while, so the card terminal saved its sales for later. I counted all of them as money, but **the bank paid us less**. And our rule is that no offline sale may be over $50! Where is the rest, and how do we stop this?",
		questions: []question{
			{
				Title: "Find the lost sale",
				Do: []string{
					"[[report]] Look for a sale that was handed over, but **never paid**.",
				},
				Ask: "What is the ID of the sale the store lost?",
				Yes: "The card terminal saved it while the line was down. The goods were gone before the bank could say no.",
			},
			{
				Title: "Why did the bank refuse it?",
				Do: []string{
					"[[messages]] Type the sale ID in the Find box, and open the row.",
				},
				Ask: "Which response code did the bank give it?",
				Yes: "51: insufficient funds. With a line, this sale would have been refused at once.",
			},
		},
		hints: []string{
			"The sales report shows how each sale ended. Look for Not paid.",
			"In Messages, offline sales have their own type, 0220. The response has its code in field 39.",
			"That gives you both answers. Now the rule: how could a sale over $50 go through offline at all? Which part decides that?",
			"The shop's own computer decides, before the bank ever hears of the sale. In Settings, look at the limits under Checkout.",
			"Set the limit for one offline sale back to 50.00, and press Save and restart. A setting only counts once the program has read it.",
		},
		learned: learned{
			Cause:   "The checkout's offline limit had been raised to $5,000. It accepted a large sale from an empty account, and the bank refused it later, when the customer was long gone.",
			Work:    "Comparing the store's list with the bank's is called reconciliation, and it happens every day. Offline selling is a choice to accept some risk, so the limit is a business rule. Somebody should have to approve a change to it.",
			Study:   "Payments: offline approval, floor limits, settlement. Security+: risk acceptance, configuration management.",
			Tell:    "One offline sale was refused by the bank after the customer had left, so that money is lost. It went through because the offline limit had been raised far above our $50 rule. The limit is back at $50, and we are finding out who changed it.",
			Explain: "Why would a store accept sales it can't check, and how does it keep the loss small?",
			Pro:     "In Wireshark, `card.type == \"0230\" && card.code != \"00\"` finds offline sales that the bank refused. [[packets]] On the command line, `nano settings/checkout.conf` opens the rule. [[terminal]]",
		},
		breakIt: func(r *run) error { return r.set(checkoutPart, "offline-sale-limit", "5000.00") },
		happen: func(r *run) error {
			if err := r.normalDay(3); err != nil {
				return err
			}
			err := r.outage(func() error {
				if _, err := r.sell("approve", between(500, 3000)); err != nil {
					return err
				}
				lost, err := r.sell("decline", between(5100, 9500))
				if err != nil {
					return err
				}
				r.answers = []string{lost.ID, cardmsg.InsufficientFunds}
				_, err = r.sell("approve", between(500, 3000))
				return err
			})
			if err != nil {
				return err
			}
			return r.normalDay(3)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The checkout refuses offline sales over $50"}
			limit, err := strconv.ParseFloat(r.parts[checkoutPart].loaded["offline-sale-limit"], 64)
			f.OK = err == nil && limit > 0 && limit <= 50 && r.parts[checkoutPart].running()
			if !f.OK {
				f.Detail = "The checkout that is running now would still accept a larger one, or none at all."
			}
			return f
		},
	},
	{
		id: "cards-in-plain-sight", title: "The auditor's visit", track: "Security", level: "Medium",
		complaint: "I believe that **anyone who can plug into the network** between your payment processor and the bank can read your customers' card numbers. Show me that I'm wrong, or close it. Take today's sale of {amount} as the test.",
		questions: []question{
			{
				Title: "Be the stranger",
				Do: []string{
					"[[messages]] Find the **{amount}** sale, and click it.",
					"Open **As it really travels**. That is what a stranger on the network sees.",
				},
				Ask: "What is the full card number of the {amount} sale?",
				Yes: "The table hides the middle of the number, as the card rules ask. The network hides nothing. The auditor is right.",
			},
			{
				Title: "Which line is open?",
				Do: []string{
					"[[connections]] Click a call to port **{company}**, the payment processor, and one to port **{bank}**, the bank.",
				},
				Ask:     "On which line can a stranger read along?",
				Choices: []string{"Only from the shop to the payment processor", "Only from the payment processor to the bank", "On both"},
				Yes:     "The shop's line is locked with TLS. The line to the bank isn't.",
			},
		},
		hints: []string{
			"The table of a message hides the middle of the card number. Open As it really travels, below it. The card number is marked.",
			"So the line from the shop is encrypted, and the line to the bank isn't. In Settings, two companies have something that is switched off.",
			"A line has two ends. The bank has to show a certificate, and the payment processor has to check who signed it.",
			"Switch both on: under Bank, the certificate and its key, and under Payment processor, the signer that it trusts for the bank. Save and restart each of them.",
			"Prove it worked, as an auditor would: make a new sale, and look for it in Messages. A stranger can't read it any more, and neither can this page.",
		},
		learned: learned{
			Cause:   "The line to the bank carried card numbers as plain text. Now it uses TLS, and the payment processor checks that it is really talking to the bank.",
			Work:    "The card industry's rules (PCI DSS) demand strong encryption for card numbers on open, public networks, and many companies encrypt private lines too. An auditor wants proof, so a before and after recording is exactly what to hand over.",
			Study:   "Security+: data in transit, encryption, sniffing. CCNA: TLS, network segmentation.",
			Tell:    "The auditor was right: card numbers could be read on the line to the bank. That line is now encrypted, and I can show a recording from before and after. We have no sign that anyone read them, but we can't rule it out.",
			Explain: "Why encrypt a private line that only two companies share?",
			Pro:     "In Wireshark, `card.amount == \"{amount}\"` finds the sale, with the whole card number under Card message. [[packets]] After the repair, the same port only shows TLS. On the command line, the two settings are in `nano settings/bank.conf` and `nano settings/payment-processor.conf`. A # in front of a line switches it off. [[terminal]]",
		},
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			r.amount = between(10100, 19900)
			number := madeUpCard()
			if _, _, err := r.askCompany(newVisitor(r, checkoutPart), "STORE001", number, r.amount); err != nil {
				return err
			}
			r.answers = []string{number, "Only from the payment processor to the bank"}
			return r.normalDay(2)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The bank no longer accepts card messages that anyone can read"}
			f.OK = !r.answersPlainly("bank", companyPart)
			if !f.OK {
				f.Detail = "A message sent without encryption still got an answer."
			}
			return f
		},
	},
	{
		id: "strange-sales", title: "One dollar at a time", track: "Security", level: "Hard",
		complaint: "We keep getting **$1.00 sales from you for cards that don't exist**, one after another. Your store, STORE001, isn't making them. Find out who is and what they have learned, and shut them out. Please hurry.",
		questions: []question{
			{
				Title: "Who is it?",
				Do: []string{
					"[[messages]] Open one of the **$1.00** sales. Field **41** is the card terminal.",
				},
				Ask: "Which terminal ID do the strange sales use?",
				Yes: "Nobody at the payment processor knows this one. It was served anyway.",
			},
			{
				Title: "What have they learned?",
				Do: []string{
					"Nearly all of them get code **14**, invalid card number. Find the one that **doesn't**.",
				},
				Ask: "One card got a different answer from the rest. What are its last four digits?",
				Yes: "That answer told the thieves that the card exists. This is called card testing, and the bank has to replace that card.",
			},
		},
		hints: []string{
			"Watch them arrive: press Look again in Messages. The terminal ID is inside the message, in field 41.",
			"Most answers are 14. Type 63 in the Find box in Messages, and look at which card got that answer.",
			"Now ask why the payment processor listens to a terminal it doesn't know. A terminal ID is only a name, and anyone can type a name.",
			"Your own checkout also has a certificate, which can't be made up. In Settings, look for something under Payment processor that is switched off, and read its note.",
			"Switch it on, and press Save and restart. Then see in Logs what happens to the next try.",
		},
		learned: learned{
			Cause:   "Thieves were testing made-up card numbers through the payment processor, which accepted sales from anyone who could reach it. Now it only talks to checkouts that prove who they are with their own certificate.",
			Work:    "Card testing is common on real shops. Signs are many small amounts, many cards, one source and mostly declines. Teams also limit how many tries one source gets, and give the same vague answer for every decline.",
			Study:   "Security+: authentication against identification, mutual TLS, enumeration attacks, indicators of attack.",
			Tell:    "Someone was testing card numbers through the payment processor, using a terminal that isn't yours. Your store did nothing wrong. We now refuse terminals that can't prove who they are, and the bank knows which card to replace.",
			Explain: "Why is checking the terminal's certificate stronger than keeping a list of allowed terminal IDs?",
			Pro:     "On the command line, `tail -f logs/payment-processor.log` shows the sales as they arrive, and `grep '\"code\":\"63\"' logs/payment-processor.log` finds the odd one. [[terminal]] In Wireshark, the filter is `card.amount == \"$1.00\"`. [[packets]]",
		},
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			r.robber = startRobber(r)
			r.facts = map[string]string{"kiosk": r.robber.terminal}
			r.answers = []string{r.robber.terminal, r.robber.target[len(r.robber.target)-4:]}
			if !until(20*time.Second, func() bool { return r.robber.hits.Load() > 0 }) {
				return fmt.Errorf("the strange sales didn't get through. Start the drill again")
			}
			return r.normalDay(2)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The strange sales are turned away"}
			select {
			case r.robber.hurry <- true:
			default:
			}
			accepted, tried := r.robber.accepted.Load(), r.robber.tried.Load()
			until(6*time.Second, func() bool { return r.robber.tried.Load() >= tried+3 })
			f.OK = r.robber.accepted.Load() == accepted && r.robber.tried.Load() >= tried+3
			if !f.OK {
				f.Detail = "The payment processor is still passing them on to the bank."
			}
			return f
		},
	},
	{
		id: "everything-works", title: "Everything works", track: "Security", level: "Hard",
		complaint: "I know that all your sales work. That's what worries me. **Cards that were used at your store are being sold online.** They leak somewhere between the shop and us. Find the place, and close it.",
		questions: []question{
			{
				Title: "Follow one sale",
				Read:  "There is no error to look for. Check that every message goes **where it should, and nowhere else**.",
				Do: []string{
					"[[messages]] Look at one amount. A sale should go to the bank **once**.",
					"[[settings]] On which port does the bank really listen? It is under Bank, in **Addresses and files**.",
				},
				Ask: "Which port is the thief listening on?",
				Yes: "The stranger reads every card, and passes the message on to the real bank. So everything works, and nobody notices.",
			},
		},
		hints: []string{
			"Draw the path: shop, payment processor, bank. How many times should a sale travel to the bank?",
			"In Messages, every sale is there twice, sent to two different ports. One of them is the bank.",
			"In Settings, the bank says on which port it listens. The other port belongs to a stranger.",
			"Now look at whom the payment processor calls. It is in Settings too, under Payment processor, in Addresses and files.",
			"Point the payment processor straight at the bank's real port, and press Save and restart.",
		},
		learned: learned{
			Cause:   "The payment processor had been pointed at a stranger, who read every card and passed the message on to the real bank. Everything worked, so nobody noticed.",
			Work:    "This is a man in the middle. Monitoring that only asks \"does it work?\" never finds it. What finds it: comparing settings with an approved copy, knowing which connections are normal, and TLS with certificate checks, which would have refused the stranger.",
			Study:   "Security+: on-path attacks, baselines, file integrity monitoring. CCNA: following a TCP conversation.",
			Tell:    "Cards used at your store were being copied on their way to the bank. We have closed that route. Please don't discuss it with customers yet: the bank's fraud team will contact the people affected, and we are keeping the evidence for them.",
			Explain: "Every sale works, but cards are leaking. Where do you look, and in what order?",
			Pro:     "In Wireshark, engineers open Statistics, then Conversations, then the TCP tab, to see who talks to whom. [[packets]] On the command line, `{listeners}` shows every program that listens, and on which port. [[terminal]]",
		},
		breakIt: func(r *run) error {
			var err error
			if r.relay, err = r.place.spy(r.lab); err != nil {
				return err
			}
			return r.set(companyPart, "bank", r.at("stranger"))
		},
		happen: func(r *run) error {
			r.answers = []string{strconv.Itoa(r.ports.Stranger)}
			return r.normalDay(5)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Cards no longer pass through anyone else"}
			f.OK = r.relay.open() == 0 && r.parts[companyPart].running()
			if !f.OK {
				f.Detail = "The thief still sees every sale."
			}
			return f
		},
	},
}

func (d *drill) parts() []string {
	if d.needs == nil {
		return threeParts
	}
	return d.needs
}

// road is the way that a sale takes, or the settings if the drill is about those.
func (d *drill) road() []string {
	switch parts := d.parts(); {
	case slices.Contains(parts, settingsPart):
		return []string{checkoutPart, settingsPart}
	case slices.Contains(parts, switchPart):
		return []string{checkoutPart, companyPart, switchPart, bankPart}
	default:
		return []string{checkoutPart, companyPart, bankPart}
	}
}

// normal is an answer without what doesn't matter: $5,000.00 is 5000.
func normal(answer string) string {
	s := strings.ToUpper(strings.Map(func(c rune) rune {
		if strings.ContainsRune(" -$,", c) {
			return -1
		}
		return c
	}, answer))
	return strings.TrimSuffix(strings.TrimPrefix(s, "THE"), ".00")
}

// told is what the page hears about one answer.
type told struct {
	OK  bool   `json:"ok"`
	Yes string `json:"yes,omitempty"`
}

// one compares the answer to one question.
func (d *drill) one(r *run, i int, answer string) (t told, err error) {
	if i < 0 || i >= len(d.questions) || d.counted {
		return t, errors.New("this answer can't be checked by itself")
	}
	if d.refresh != nil {
		if err := d.refresh(r); err != nil {
			return t, err
		}
	}
	if given := normal(answer); given != "" && given == normal(r.answers[i]) {
		t.OK, t.Yes = true, r.fill(d.questions[i].Yes)
	}
	return t, nil
}

// check reports whether the drill is solved. It gives nothing away.
func (d *drill) check(r *run, answers []string) (findings []finding, solved bool) {
	// A changed file counts, even if no part was restarted for it.
	if err := r.place.send(r.lab); err != nil {
		return []finding{{Name: "The lab still answers", Detail: err.Error()}}, false
	}
	if d.refresh != nil {
		if err := d.refresh(r); err != nil {
			return []finding{{Name: "The lab still answers", Detail: err.Error()}}, false
		}
	}
	right := 0
	for i, question := range d.questions {
		given := ""
		if i < len(answers) {
			given = normal(answers[i])
		}
		f := finding{Name: r.fill(question.Ask), OK: given != "" && given == normal(r.answers[i])}
		switch {
		case given == "":
			f.Detail = "No answer yet."
		case !f.OK:
			f.Detail = "Not right. Look at the evidence again."
		}
		if f.OK {
			right++
		}
		findings = append(findings, f)
	}
	if d.counted {
		f := finding{Name: "Your calls on the alerts", OK: right == len(d.questions)}
		if !f.OK {
			f.Detail = fmt.Sprintf("%d of %d are right.", right, len(d.questions))
		}
		findings = []finding{f}
	}
	if !d.noSales {
		findings = append(findings, r.testSales()...)
	}
	if d.fixed != nil {
		findings = append(findings, d.fixed(r))
	}
	solved = true
	for _, f := range findings {
		solved = solved && f.OK
	}
	return findings, solved
}

func (r *run) fill(text string) string {
	for name, value := range r.facts {
		text = strings.ReplaceAll(text, "{"+name+"}", value)
	}
	return r.lab.fill(strings.ReplaceAll(text, "{amount}", dollars(r.amount)))
}

// testSales proves that the lab works: one sale with each card, each taken once.
func (r *run) testSales() []finding {
	time.Sleep(2500 * time.Millisecond) // the card terminal only looks at its line every 2 seconds
	online := finding{Name: "The card terminal has a line to the bank", OK: until(6*time.Second, r.online)}
	if !online.OK {
		online.Detail = "The light is still red."
		return []finding{online}
	}
	findings := []finding{online}
	for _, card := range []struct {
		name, title, code string
		status            pos.Status
	}{
		{"approve", "Everyday card pays", cardmsg.Approved, pos.Approved},
		{"bankpin", "Bank PIN card pays", cardmsg.Approved, pos.Approved},
		{"decline", "Empty card is declined for having no money", cardmsg.InsufficientFunds, pos.Declined},
	} {
		f := finding{Name: card.title}
		o, err := r.sell(card.name, 100)
		switch {
		case err != nil:
			f.Detail = "The card terminal stopped answering."
		case o.Status != card.status || o.Code != card.code:
			f.Detail = strings.TrimSpace(fmt.Sprintf("The card terminal said: %s %s %s", o.Status, o.Code, o.Reason))
			if o.Code == cardmsg.PINBlocked || strings.Contains(o.Reason, "blocked") {
				f.Detail += ". Three wrong PINs block a card. Start the drill again to get a new one."
			}
		default:
			taken := 0
			lines, _ := r.bankLog(o.ID)
			for _, b := range lines {
				if b.Msg == "sale answered" && b.Code == card.code {
					taken++
				}
			}
			f.OK = taken == 1
			if !f.OK {
				f.Detail = fmt.Sprintf("The bank's log shows this sale %d times.", taken)
			}
		}
		findings = append(findings, f)
	}
	return findings
}

func (r *run) stopAll() {
	if r.robber != nil {
		r.robber.stop()
	}
	if r.relay != nil {
		r.relay.stop()
	}
	r.lab.stopAll()
}
