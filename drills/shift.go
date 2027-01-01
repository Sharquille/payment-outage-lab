package drills

// SPOILERS: the alert queue and which alerts are real.

import (
	"fmt"
	"math/rand/v2"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pos"
)

const (
	realAlert     = "Real problem"
	harmlessAlert = "Harmless"
)

func alert(title, text string, first ...string) question {
	return question{Title: title, Read: text, Do: first, Ask: "Your call", Choices: []string{realAlert, harmlessAlert}}
}

var shiftDrills = []drill{
	{
		id: "morning-shift", title: "Six alerts before coffee", track: "On shift", level: "Hard", counted: true,
		complaint: "Six alerts came in tonight and we didn't get to any of them, sorry! Please decide **which are real and which are harmless**. Then close the hole that let the real ones in. Remember: ignoring a real one is worse than checking a harmless one.",
		questions: []question{
			alert("Alert 1: wrong PIN, then a payment", "Card ending 4444 was refused for a wrong PIN in sale **{typo}**. Seconds later the same card paid the same amount.",
				"[[logs]] Type the sale ID in the Find box, and read what happened. Do this for every alert.",
				"[[report]] Compare it with what our own card terminal wrote down."),
			alert("Alert 2: invalid card numbers", "The bank refused {tries} sales in a row with code 14, invalid card number. They came from terminal **{kiosk}**."),
			alert("Alert 3: approved, then reversed", "The bank approved sale **{lost}** for {amount}. Four seconds later it was reversed."),
			alert("Alert 4: refused twice", "Card ending 0002 was refused two times in a row with code 51."),
			alert("Alert 5: one invalid card number", "The bank refused sale **{ghost}** for {ghost-amount} with code 14, invalid card number. It came from our own terminal, STORE001."),
			alert("Alert 6: messages with nobody in the shop", "The payment processor sends the bank a small message, again and again, even when nobody is buying anything."),
		},
		hints: []string{
			"Don't decide from the title. For each alert, find the whole story. Type its sale ID, card or terminal in the Find box in Logs, and in Messages.",
			"A harmless alert has an ordinary story with an end: people mistype, accounts run empty, answers get lost. Did the customer pay after all? Did the money come back?",
			"Now compare two sources that should agree. Every sale our card terminal ever made is in the sales report. The payment processor's log says what it was sent in our card terminal's name. Is anything in one and not in the other?",
			"Two alerts are real. Someone tried cards from {kiosk}, which isn't ours, and someone sent sale {ghost} in our card terminal's name: the card terminal never made it.",
			"Both got in because the payment processor serves anyone who can reach it. In Settings, switch on its check of the shop's certificate, and press Save and restart.",
		},
		learned: learned{
			Cause:   "Four alerts were ordinary life: a mistyped PIN, a lost answer that was reversed as it should be, an empty account, and the heartbeat between two computers. Two were an attack: strangers used the payment processor, once under a name of their own and once under ours.",
			Work:    "Most alerts at a security desk turn out to be harmless, and that is the danger: after the tenth one, people stop looking. Close a harmless alert with one line on why. Pass a real one on with what you found, what you ruled out, and what is still open. Then ask how to make the harmless ones quieter.",
			Study:   "Security+: true and false positives, log correlation, alert tuning, escalation.",
			Tell:    "I checked all six alerts. Four are harmless, and I noted why. Two are real: someone outside sent card sales to our payment processor, once pretending to be our terminal. None were paid. Strangers are now shut out. Still open: where they came from, and whether they tried other shops.",
			Explain: "How do you tell a harmless alert from a real one without trusting the title?",
			Pro:     "On the command line, `../scripts/trace.sh <sale ID> logs/*.log` tells the whole story of one sale, in order of time. [[terminal]] In Wireshark, the filter `card` shows every message to the bank. [[packets]]",
		},
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			cents := between(1200, 4900)
			typo, err := r.sellWithPIN("bankpin", "1243", cents)
			if err != nil {
				return err
			}
			if _, err := r.sell("bankpin", cents); err != nil {
				return err
			}
			kiosk, tries := fmt.Sprintf("KIOSK%03d", rand.IntN(1000)), 5+rand.IntN(4)
			outsider := newVisitor(r, internet)
			for range tries {
				if _, _, err := r.stranger(outsider, kiosk, between(100, 300)); err != nil {
					return err
				}
			}
			r.amount = between(5100, 8900)
			if err := r.loseNextReply(); err != nil {
				return err
			}
			lost, err := r.sell("approve", r.amount)
			if err != nil {
				return err
			}
			for range 2 {
				if _, err := r.sell("decline", between(1000, 9000)); err != nil {
					return err
				}
			}
			ghostCents := between(10100, 19900)
			ghost, _, err := r.stranger(outsider, "STORE001", ghostCents)
			if err != nil {
				return err
			}
			r.facts = map[string]string{
				"typo": typo.ID, "kiosk": kiosk, "tries": fmt.Sprint(tries), "lost": lost.ID,
				"ghost": ghost, "ghost-amount": dollars(ghostCents),
			}
			r.answers = []string{harmlessAlert, realAlert, harmlessAlert, harmlessAlert, realAlert, harmlessAlert}
			return r.normalDay(2)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The payment processor turns strangers away"}
			_, status, err := r.stranger(newVisitor(r, internet), "LABCHECK", 100)
			f.OK = (err != nil || status == pos.Offline) && r.parts[companyPart].running()
			if !f.OK {
				f.Detail = "A sale that didn't come from our card terminal was still passed on to the bank. It was the lab's own try: in the logs, its terminal is LABCHECK."
			}
			return f
		},
	},
}

// stranger sends one sale with a card that doesn't exist.
func (r *run) stranger(who visitor, terminal string, cents int64) (id string, status pos.Status, err error) {
	id, result, err := r.askCompany(who, terminal, madeUpCard(), cents)
	if err == nil && result.Status == pos.Declined && result.Code != cardmsg.UnknownCard {
		return id, result.Status, fmt.Errorf("a made-up card was answered with %s", result.Code)
	}
	return id, result.Status, err
}
