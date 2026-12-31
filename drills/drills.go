package drills

// SPOILERS: this file holds every fault and every answer. Do the drills first.

import (
	"encoding/json"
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
	Title   string   `json:"title,omitempty"`
	Read    string   `json:"read,omitempty"`
	More    string   `json:"more,omitempty"` // good to know, but not needed for the answer
	Do      []string `json:"do,omitempty"`   // one action each. [[till]] and the like are buttons, see board.js
	Ask     string   `json:"ask"`
	Choices []string `json:"choices,omitempty"`
}

func ask(questions ...string) (list []question) {
	for _, q := range questions {
		list = append(list, question{Ask: q})
	}
	return list
}

// learned is shown once a drill is solved.
type learned struct {
	Cause   string `json:"cause"`
	Work    string `json:"work"`    // how it is handled in a real job
	Study   string `json:"study"`   // where it fits in the certificates
	Tell    string `json:"tell"`    // what the learner could write to the store
	Explain string `json:"explain"` // a question to answer out loud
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

var all = slices.Concat(lessons, declineCases, networkDrills, webDrills, settingsDrills, switchDrills, networkCases, shiftDrills)

var networkDrills = []drill{
	{
		id: "all-cards-offline", title: "No card reaches the bank", track: "Networks and servers", level: "Easy",
		complaint: "We just opened, and no card gets through to the bank. The card terminal has a red light and only takes small amounts. Your people changed some settings last night. Is it that?",
		hints: []string{
			"Work along the path: checkout, payment company, bank. All three programs say they are running, so look at the lines between them.",
			"Read what the payment company says about its bank line: `tail logs/payment-company.log`",
			"In Wireshark, type this filter: `tcp.flags.reset == 1`. A reset right after a SYN nearly always means that nothing is listening on that port.",
			"See which port the bank really listens on: `grep listening logs/bank.log`. Compare it with the bank line in settings/payment-company.conf.",
			"Correct the port in settings/payment-company.conf, save it, and restart the payment company.",
		},
		learned: learned{
			Cause:   "The payment company was calling the bank on the wrong port. The computer answered every SYN with a reset: \"nothing is listening here\".",
			Work:    "\"Connection refused\" usually means that you reached the computer, but no program is listening there. \"Timed out\" usually means that something on the way dropped you. A firewall can cause either one, so check before you blame anyone. Telling them apart in the first minute decides who you call. After any change, test a real sale before going home.",
			Study:   "CCNA: TCP three-way handshake, ports. Security+: change management.",
			Tell:    "Cards were not reaching the bank since last night because of a wrong setting on our side. It is fixed, and a test sale went through at the card terminal. Sales the card terminal saved overnight have been sent, so please check your report for any marked \"not paid\".",
			Explain: "What is the difference between \"connection refused\" and \"timed out\", and what would you check for each?",
		},
		breakIt: func(r *run) error {
			// A port next to the right one, with nothing on it.
			return r.set(companyPart, "bank", net.JoinHostPort(r.place.host("bank"), strconv.Itoa(r.ports.Stranger)))
		},
	},
	{
		id: "bank-running-no-answer", title: "\"It's not us\"", track: "Networks and servers", level: "Medium",
		complaint: "Cards worked all morning, and then every answer stopped. I called the bank. They say: \"Our server is up, the program is running and the port is open. It's not us.\" Can you find out if that's true?",
		hints: []string{
			"Test their claim yourself. Does the port open? `{on-payment-company}nc -vz {bank-host} {bank}`",
			"An open port only proves that the computer answers. Use the filter `card` in Wireshark, and look for a question that never gets its answer.",
			"0800 means \"are you there?\" and 0810 means \"yes\". The computer confirms receiving each 0800 (ACK), but who should send the 0810? Compare the last lines that both sides wrote, `tail -3 logs/payment-company.log` and `tail -3 logs/bank.log`, and look at the clock.",
			"Look at the program's state: `{bank-state}`. A T in the second column means frozen.",
			"Restart the bank. In a real job, save the evidence first: once it restarts, the frozen program is gone.",
		},
		learned: learned{
			Cause:   "The bank's program was frozen. The operating system still opened connections and confirmed every packet for it, so the port looked healthy.",
			Work:    "\"The port is open\" doesn't mean \"the service works\". That is why card networks send 0800 messages all day, and why good monitoring makes a test sale instead of only checking a port.",
			Study:   "CCNA: the transport layer against the application layer. Security+: monitoring, availability.",
			Tell:    "Card sales stopped because the bank's system froze while still looking healthy. We proved it with a recording of the traffic, and the bank restarted it. Cards work again, and we have asked the bank for the cause.",
			Explain: "A supplier says their server is up, but you get no answers. How do you prove where the fault is?",
		},
		happen: func(r *run) error {
			if err := r.normalDay(4); err != nil {
				return err
			}
			return r.freeze(bankPart)
		},
	},
	{
		id: "nothing-changed", title: "Nobody changed anything", track: "Networks and servers", level: "Medium",
		complaint: "Since midnight, every card is refused or only saved for later. We haven't touched anything, and the bank says that its side is quiet but healthy. I have customers walking out!",
		hints: []string{
			"The bank line is healthy, so look at the step before it. Make a small sale, then read the checkout's own words: `tail logs/checkout.log`",
			"In Wireshark, use the filter `tcp.port == 8443`. The connection opens, a few packets pass, and then one side hangs up. Open the recording with the checkout's keys to read the alert.",
			"Find the cert line in settings/payment-company.conf, and look inside that file: `openssl x509 -in certs/gateway-a.pem -noout -text`. Read the lines Not After and Subject Alternative Name. Do the same for the other gateway files in certs.",
			"There are three certificates. One is out of date and one is for another address. Check both the dates and the names before choosing.",
			"Put the right file on the cert line of settings/payment-company.conf, and restart the payment company.",
		},
		learned: learned{
			Cause:   "The payment company's certificate ran out at midnight. The checkout did the right thing by refusing to send card data to it.",
			Work:    "Expired certificates cause famous outages because nothing changed, except the date. Teams keep a list of certificates with alerts at 30 and 7 days. Never \"fix\" it by turning off the certificate check: then anyone could pose as the payment company.",
			Study:   "Security+: certificates, public key infrastructure. CCNA: HTTPS and TLS.",
			Tell:    "The payment company's security certificate ran out at midnight, so your card terminal correctly refused to send card data. We installed the new one and test sales work. We are adding a reminder so this can't catch us again.",
			Explain: "Why is it dangerous to switch off certificate checking to get the shop selling again?",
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
			return r.set(companyPart, "cert", names[0])
		},
	},
	{
		id: "one-kind-of-card", title: "Only some cards fail", track: "Payments", level: "Medium",
		complaint: "Some customers get \"security check failed\" and others pay with no trouble. It's been like this since the bank renewed its settings this week. I can't see what those people have in common.",
		hints: []string{
			"Find the pattern first. Sell something with each of the three test cards. Which one fails, and what is different about it?",
			"Only the bank can check that card's PIN, so its PIN travels to the bank, locked. In Wireshark, use the filter `card.pin` and then look at the answer's response code.",
			"Code 63 means the bank couldn't trust what it received. The PIN is locked with a key that the payment company and the bank share. Do they still share it?",
			"Nobody may see the key itself, so companies compare a short fingerprint of it: `grep pin_key_check logs/bank.log logs/payment-company.log`",
			"The fingerprints differ. See which files the bank has: `ls certs`. Then correct the settings line in settings/bank.conf, and restart the bank.",
		},
		learned: learned{
			Cause:   "The bank was using an old PIN key. It couldn't open the PINs that the payment company had locked with the new one. Cards that check their own PIN never use that key.",
			Work:    "Key changes are planned by both companies together, with two people each holding part of the key. They compare the key check value on the phone before going live. \"Only one kind of card fails\" is one of the best clues in payments.",
			Study:   "Security+: symmetric keys, key management, hardware security modules.",
			Tell:    "Only cards whose PIN is checked by the bank were refused. The customers did nothing wrong, and nothing was stolen. The bank was using an old key, which is now corrected, so those customers can try again.",
			Explain: "Why do some cards keep working when the PIN key is wrong?",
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
			return r.set(bankPart, "settings", "certs/bank-2025.json")
		},
	},
	{
		id: "where-is-my-money", title: "Where is my money?", track: "Payments", level: "Medium",
		complaint: "Look at my bank app: {amount}, taken by your store. But your machine said \"Cancelled\", so I left without my groceries. Did you keep my money?",
		questions: ask(
			"What is the sale's ID?",
			"Which message gave the customer the money back? Give its 4-digit type.",
		),
		hints: []string{
			"Find the sale in the sales report by its amount. Open it to see its steps, and note the 12-character sale ID.",
			"Follow that ID through every log, in time order. `../scripts/trace.sh <sale ID> logs/*.log`",
			"Now find it in Wireshark: `card.sale == \"<sale ID>\"`. Did the bank ever answer the sale? See what the payment company sent next.",
			"The first digits tell you what a message does: 02 is a sale, 04 takes one back, 08 checks the line. The question asks for the message that was sent, not the bank's answer to it.",
		},
		learned: learned{
			Cause:   "The bank took the money, but its answer was lost on the way. The checkout didn't guess: it saved a cancel (0420) and kept sending it until the bank confirmed with 0430 and gave the money back.",
			Work:    "This is one of the most common payment complaints. No answer means \"I don't know\", never \"no\". Support finds the sale ID, looks for the reversal, and tells the customer when the money will show. If there is no reversal, that is a real loss to put right.",
			Study:   "Payments: ISO 8583 message types, reversals. Security+: logs as evidence.",
			Tell:    "Your bank took the payment, but its answer never reached our card terminal, so our system cancelled the sale four seconds later. Your bank confirmed the refund. It may take a few days to show, and here is the sale ID to quote if it doesn't.",
			Explain: "A customer was charged but the card terminal showed no answer. Walk through how you find out who has the money.",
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
		complaint: "The internet was down for a while yesterday, so the card terminal saved its sales for later. I counted all of them as money, but the bank paid us less. And our rule is that no offline sale may be over $50! Where is the rest, and how do we stop this?",
		questions: ask(
			"What is the ID of the sale the store lost?",
			"Which response code did the bank give it?",
		),
		hints: []string{
			"The sales report shows how each sale ended. Look for one that was handed over but never paid.",
			"In Wireshark, saved sales have their own type: `card.type == \"0220\"`. Find the 0230 answer that isn't approved: `card.type == \"0230\" && card.code != \"00\"`",
			"That gives you both answers. Now the rule: how could a sale over $50 go through offline at all? Which part decides that?",
			"The checkout decides, before the bank ever hears of the sale. Read settings/checkout.conf.",
			"Set offline-sale-limit back to 50.00 and restart the checkout. A setting only counts once the program has read it.",
		},
		learned: learned{
			Cause:   "The checkout's offline limit had been raised to $5,000. It accepted a large sale from an empty account, and the bank refused it later, when the customer was long gone.",
			Work:    "Comparing the store's list with the bank's is called reconciliation, and it happens every day. Offline selling is a choice to accept some risk, so the limit is a business rule. Somebody should have to approve a change to it.",
			Study:   "Payments: offline approval, floor limits, settlement. Security+: risk acceptance, configuration management.",
			Tell:    "One saved sale was refused by the bank after the customer had left, so that money is lost. It went through because the offline limit had been raised far above our $50 rule. The limit is back at $50, and we are finding out who changed it.",
			Explain: "Why would a store accept sales it can't check, and how does it keep the loss small?",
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
		complaint: "I believe that anyone who can plug into the network between your payment company and the bank can read your customers' card numbers. Show me that I'm wrong, or close it. Take today's sale of {amount} as the test.",
		questions: ask(
			"What is the full card number of the {amount} sale?",
		),
		hints: []string{
			"The logs only keep the last four digits, on purpose. The full number has to come from the packets.",
			"In Wireshark, use the filter `card.amount == \"{amount}\"`. Open the card message in the lower half of the window. Compare it with `tcp.port == 8443`, where you can't read anything.",
			"So the line from the checkout is encrypted, and the line to the bank isn't. Both ends have to agree to encrypt it. Read the notes in settings/bank.conf and settings/payment-company.conf.",
			"Remove the # and the space in front of cert and key in bank.conf, and in front of bank-ca in payment-company.conf. Restart both.",
			"Prove it worked, as an auditor would: make a new sale, open the recording again, and see that the newest packets on port 5001 say TLS.",
		},
		learned: learned{
			Cause:   "The line to the bank carried card numbers as plain text. Now it uses TLS, and the payment company checks that it is really talking to the bank.",
			Work:    "The card industry's rules (PCI DSS) demand strong encryption for card numbers on open, public networks, and many companies encrypt private lines too. An auditor wants proof, so a before and after recording is exactly what to hand over.",
			Study:   "Security+: data in transit, encryption, sniffing. CCNA: TLS, network segmentation.",
			Tell:    "The auditor was right: card numbers could be read on the line to the bank. That line is now encrypted, and I can show a recording from before and after. We have no sign that anyone read them, but we can't rule it out.",
			Explain: "Why encrypt a private line that only two companies share?",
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
			r.answers = []string{number}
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
		complaint: "We keep getting $1.00 sales from you for cards that don't exist, one after another. Your store, STORE001, isn't making them. Find out who is and what they have learned, and shut them out. Please hurry.",
		questions: ask(
			"Which terminal ID do the strange sales use?",
			"One card got a different answer from the rest, so the thieves now know it is real. What are its last four digits?",
		),
		hints: []string{
			"Watch them arrive: `tail -f logs/payment-company.log`. In Wireshark, use the filter `card.amount == \"$1.00\"`. The terminal ID is inside the message.",
			"Most answers are code 14, unknown card. Look for the ones that aren't: `grep '\"code\":\"63\"' logs/payment-company.log`, then find that sale ID's card.",
			"A different answer tells the thief \"this card exists\". That is called card testing. Now ask why the payment company listens to a terminal it doesn't know.",
			"A terminal ID is only a name, and anyone can type a name. Your checkout also has a certificate, certs/STORE001.pem, which can't be made up. Read the last lines of settings/payment-company.conf.",
			"Remove the # and the space in front of store-ca, and restart the payment company. Then look at what its log says about the next try.",
		},
		learned: learned{
			Cause:   "Thieves were testing made-up card numbers through the payment company, which accepted sales from anyone who could reach it. Now it only talks to checkouts that prove who they are with their own certificate.",
			Work:    "Card testing is common on real shops. Signs are many small amounts, many cards, one source and mostly declines. Teams also limit how many tries one source gets, and give the same vague answer for every decline.",
			Study:   "Security+: authentication against identification, mutual TLS, enumeration attacks, indicators of attack.",
			Tell:    "Someone was testing card numbers through the payment company, using a terminal that isn't yours. Your store did nothing wrong. We now refuse terminals that can't prove who they are, and the bank knows which card to replace.",
			Explain: "Why is checking the terminal's certificate stronger than keeping a list of allowed terminal IDs?",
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
				f.Detail = "The payment company is still passing them on to the bank."
			}
			return f
		},
	},
	{
		id: "everything-works", title: "Everything works", track: "Security", level: "Hard",
		complaint: "I know that all your sales work. That's what worries me. Cards that were used at your store are being sold online. They leak somewhere between the shop and us. Find the place, and close it.",
		questions: ask(
			"Which port is the thief listening on?",
		),
		hints: []string{
			"There is no error to look for, so check that each line goes where it should. Draw the path: checkout to payment company to bank, with the port of each step.",
			"In Wireshark, open Statistics, then Conversations, then the TCP tab. How many programs handle a card message on its way to the bank?",
			"Use the filter `card.type == \"0200\"`. Each sale shows up twice, on two different ports. A sale should only make that trip once.",
			"See who is listening: `{listeners}`. Then compare the port in `grep listening logs/bank.log` with the bank line in settings/payment-company.conf.",
			"Point the payment company straight at the bank's real port, and restart it.",
		},
		learned: learned{
			Cause:   "The payment company had been pointed at a stranger, who read every card and passed the message on to the real bank. Everything worked, so nobody noticed.",
			Work:    "This is a man in the middle. Monitoring that only asks \"does it work?\" never finds it. What finds it: comparing settings with an approved copy, knowing which connections are normal, and TLS with certificate checks, which would have refused the stranger.",
			Study:   "Security+: on-path attacks, baselines, file integrity monitoring. CCNA: following a TCP conversation.",
			Tell:    "Cards used at your store were being copied on their way to the bank. We have closed that route. Please don't discuss it with customers yet: the bank's fraud team will contact the people affected, and we are keeping the evidence for them.",
			Explain: "Every sale works, but cards are leaking. Where do you look, and in what order?",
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

// check reports whether the drill is solved. It gives nothing away.
func (d *drill) check(r *run, answers []string) (findings []finding, solved bool) {
	normal := func(s string) string {
		s = strings.ToUpper(strings.Map(func(c rune) rune {
			if strings.ContainsRune(" -$,", c) {
				return -1
			}
			return c
		}, s))
		return strings.TrimSuffix(strings.TrimPrefix(s, "THE"), ".00")
	}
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
