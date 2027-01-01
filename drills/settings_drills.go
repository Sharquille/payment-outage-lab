package drills

// SPOILERS: faults and answers of the terminal settings drills.

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"time"

	"payment-outage-lab/pos"
)

const settingsConf = `
# Where the checkout fetches its settings.
settings-server = https://{settings-at}
# Refuse settings that weren't signed by the payment processor.
settings-key = certs/settings-signer.json
`

var settingsDrills = []drill{
	{
		id: "settings-refused", title: "\"Just switch the check off\"", track: "Security", level: "Hard", needs: withSettings,
		complaint: "The card terminal won't take its new settings. It says \"Settings refused. The signature is wrong\". The help desk told me: \"**Take the settings-key line out and it will work. Everyone does that.**\" Should I?",
		questions: []question{
			{
				Title: "What did it refuse?",
				Do: []string{
					"[[till]] Press **Get new settings**, and read the message.",
					"[[files]] Compare the settings that the server sends with the approved copy. The amounts are in **cents**.",
				},
				Ask: "Which offline sale limit was the card terminal being offered, in dollars?",
				Yes: "Somebody changed the file after it was signed, so the signature no longer matches. The check did its job.",
			},
		},
		hints: []string{
			"Before you switch off a check, find out what it caught. Look at what the server is sending.",
			"In Files, click the file. The green lines are what the server sends now. 100 cents are one dollar.",
			"Do those limits look like something a payment processor would choose? Somebody changed the file after it was signed.",
			"In Settings you could switch the check off, and the card terminal would take anything from anyone. The file is what's wrong, not the check.",
			"Put the approved copy back in Files. The card terminal will accept it on the next try, with its check still on.",
		},
		learned: learned{
			Cause:   "Someone had changed the settings file on the server and raised the offline limit. The signature no longer matched, so the card terminal refused it. The card terminal was right, and the help desk was wrong.",
			Work:    "\"Just turn the check off\" is common advice, and it is how attackers get in. A signature proves who made a file and that nobody touched it since. TLS can't do that. It proves who you are talking to and protects the trip, but a file that was changed on the server arrives safely, still changed. Now it is a security incident: keep the changed file, find out who could write to that folder, and see which card terminals have checks turned off.",
			Study:   "Security+: digital signatures, integrity against confidentiality, social engineering, incident response.",
			Tell:    "Your card terminal refused new settings because they had been changed by someone who shouldn't have. Your card terminal did its job, and no wrong settings were used. The right ones are back. If anyone asks you to turn off a security check, please call us first.",
			Explain: "The connection was encrypted and the certificate was fine. Why wasn't that enough?",
			Pro:     "In a normal recording, the settings are locked inside TLS. Opened with the checkout's keys, the filter `json` shows them. [[packets]] On the command line, `diff certs/terminal-settings/STORE001.json certs/terminal-settings/approved/STORE001.json` compares the two files. [[terminal]]",
		},
		breakIt: func(r *run) error {
			if err := r.add(checkoutPart, settingsConf); err != nil {
				return err
			}
			folder := r.path("certs", "terminal-settings")
			good, err := os.ReadFile(folder + "/STORE001.json")
			if err != nil {
				return err
			}
			if err := os.Mkdir(folder+"/approved", 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(folder+"/approved/STORE001.json", good, 0o644); err != nil {
				return err
			}
			var s pos.Settings
			if err := json.Unmarshal(good, &s); err != nil {
				return err
			}
			r.amount = []int64{2500_00, 5000_00, 7500_00}[rand.IntN(3)]
			s.OfflineSaleLimit, s.OfflineTotalLimit = r.amount, 4*r.amount
			bad, err := json.MarshalIndent(s, "", "  ")
			if err != nil {
				return err
			}
			return os.WriteFile(folder+"/STORE001.json", bad, 0o644)
		},
		happen: func(r *run) error {
			r.answers = []string{strconv.FormatInt(r.amount/100, 10)}
			_, err := r.newSettings()
			return err
		},
		fixed: func(r *run) finding {
			if r.parts[checkoutPart].loaded["settings-key"] != "certs/settings-signer.json" {
				return finding{Name: "The card terminal still refuses settings that nobody signed", Detail: "It would now accept settings from anyone."}
			}
			return r.takesSettings()
		},
	},
}

// newSettings presses the card terminal's button.
func (r *run) newSettings() (said pos.Fetched, err error) {
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(r.till("/api/settings"), "application/json", bytes.NewReader(nil))
	if err != nil {
		return said, err
	}
	defer resp.Body.Close()
	return said, json.NewDecoder(resp.Body).Decode(&said)
}

func (r *run) takesSettings() finding {
	f := finding{Name: "The card terminal takes its new settings"}
	switch said, err := r.newSettings(); {
	case err != nil:
		f.Detail = "The card terminal has stopped."
	case !said.OK:
		f.Detail = "It said: " + said.Text
	default:
		f.OK = true
	}
	return f
}
