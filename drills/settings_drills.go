package drills

// SPOILERS: faults and answers of the terminal settings drills.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"payment-outage-lab/pos"
)

const syncConf = `
# Where the checkout fetches its settings, in this order.
settings-servers = https://{old-settings-at}, https://{settings-at}
# Refuse settings that weren't signed by the payment company.
settings-key = certs/settings-signer.json
`

var settingsDrills = []drill{
	{
		id: "refused-then-fine", title: "Refused, then fine", track: "Card terminal settings", level: "Medium", needs: withSettings,
		complaint: "Every morning I press \"Synchronize settings\" on the card terminal. It says \"Connection refused\", and a second later \"Synchronized\". Every store has this. The payment company says that its settings server has been up all week. Why does it fail first?",
		questions: ask("Which port refused the connection?", "Which port then answered?"),
		hints: []string{
			"Don't guess from the message. Synchronize again, then open the packets and use the filter `tcp.port == 8444 || tcp.port == 8445`.",
			"Every attempt starts with a SYN. Read the port each one goes to. An RST back means refused, and a SYN, ACK means accepted. Is it the same port both times?",
			"Two different ports means two different servers. The first one isn't there at all, and the second one is healthy. So the payment company is right, and so is the card terminal.",
			"Who told the card terminal to try the first one? Read the end of settings/checkout.conf, and compare it with `grep listening logs/settings-server.log`.",
			"Take the server that no longer exists out of the settings-servers line, and restart the checkout.",
		},
		learned: learned{
			Cause:   "The card terminal had two servers in its list. The first had been retired, so its computer refused the connection. The card terminal then moved on to the second, which worked.",
			Work:    "A retry that succeeds hides a fault. This one costs a moment today, but if the second server goes down there is nothing left. When a server is retired, someone has to remove it from every card terminal, firewall and monitor.",
			Study:   "CCNA: TCP flags, redundancy. Security+: asset management, decommissioning.",
			Tell:    "Your card terminals were first calling a settings server that was retired. They then found the working one, so no settings were missed. We removed the old address and the message is gone.",
			Explain: "A connection is refused and then succeeds. Name three possible causes, and what the packets would show for each.",
		},
		breakIt: func(r *run) error { return r.add(checkoutPart, syncConf) },
		happen: func(r *run) error {
			r.answers = []string{strconv.Itoa(r.ports.OldSettings), strconv.Itoa(r.ports.Settings)}
			_, err := r.sync()
			return err
		},
		fixed: func(r *run) finding { return r.syncsCleanly(true) },
	},
	{
		id: "refused-then-fine-again", title: "Refused, then fine, again", track: "Card terminal settings", level: "Hard", needs: withSettings,
		complaint: "We have the same thing here: \"Synchronize settings\" says \"Connection refused\", then \"Synchronized\". But only sometimes! Often it works the first time, and our list only has one server in it. Is it the same problem as at Tom's store?",
		questions: ask("Which port refused the connection?", "Which port then answered?"),
		hints: []string{
			"Press Synchronize several times, a few seconds apart. Something that fails only sometimes has a rhythm. Find the rhythm.",
			"Use the filter `tcp.port == 8445`. This time the same port refuses and later accepts. So the program behind it comes and goes.",
			"Look at that program's own log, and at the times: `tail -20 logs/settings-server.log`",
			"It closes its port to reload, every few seconds. Find the setting that decides how often, in settings/settings-server.conf. Read the note above it.",
			"Set reload-every back to 24h, and restart the settings server.",
		},
		learned: learned{
			Cause:   "The settings server was closing its port every 4 seconds to reload. Anyone who called while it was closed was refused. The card terminal tried again a second later, and by then it was often open.",
			Work:    "The message was the same as before, but the cause was different. The clue is in the packets: two ports means two servers, one port means one server that comes and goes. In real life that is a crash, a restart, a deployment or a failover. Match the times of the refusals to the server's log.",
			Study:   "CCNA: troubleshooting intermittent faults. Security+: availability, maintenance windows, log correlation.",
			Tell:    "The processor's settings server was restarting every few seconds because of a wrong setting. Your card terminals kept trying and did get their settings. The setting is corrected, and synchronizing works the first time again.",
			Explain: "How do you investigate a fault that only happens sometimes?",
		},
		breakIt: func(r *run) error {
			if err := r.add(checkoutPart, strings.Replace(syncConf, "https://{old-settings-at}, ", "", 1)); err != nil {
				return err
			}
			return r.set(settingsPart, "reload-every", "4s")
		},
		happen: func(r *run) error {
			port := strconv.Itoa(r.ports.Settings)
			r.answers = []string{port, port}
			for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
				steps, err := r.sync()
				if err != nil {
					return err
				}
				if len(steps) > 1 && steps[len(steps)-1].OK {
					return nil
				}
			}
			return fmt.Errorf("the fault didn't show itself. Start the drill again")
		},
		fixed: func(r *run) finding {
			f := r.syncsCleanly(false)
			every, err := time.ParseDuration(r.parts[settingsPart].loaded["reload-every"])
			if f.OK && (err != nil || every < time.Hour) {
				f.OK, f.Detail = false, "It worked this time, but it will fail again soon."
			}
			return f
		},
	},
	{
		id: "settings-refused", title: "\"Just switch the check off\"", track: "Card terminal settings", level: "Hard", needs: withSettings,
		complaint: "The card terminal won't take its new settings. It says \"Settings refused. The signature is wrong\". The help desk told me: \"Take the settings-key line out and it will work. Everyone does that.\" It probably would work. Should I?",
		questions: ask("Which offline sale limit was the card terminal being offered, in dollars?"),
		hints: []string{
			"Before you switch off a check, find out what it caught. Look at what the server is sending.",
			"In the normal recording, the settings are locked inside TLS: you can see that something was sent, but not what. Open the recording with the checkout's keys, and use the filter `json`.",
			"Click a row that says 200 OK, and open the JSON part below. The limits are in cents. Do they look like something a payment company would choose?",
			"Compare what is being sent with the approved copy: `diff certs/terminal-settings/STORE001.json certs/terminal-settings/approved/STORE001.json`",
			"Someone changed the file after it was signed. Put the approved copy back over it with cp. The card terminal will accept it on the next try, with its check still on.",
		},
		learned: learned{
			Cause:   "Someone had changed the settings file on the server and raised the offline limit. The signature no longer matched, so the card terminal refused it. The card terminal was right, and the help desk was wrong.",
			Work:    "\"Just turn the check off\" is common advice, and it is how attackers get in. A signature proves who made a file and that nobody touched it since. TLS can't do that. It proves who you are talking to and protects the trip, but a file that was changed on the server arrives safely, still changed. Now it is a security incident: keep the changed file, find out who could write to that folder, and see which card terminals have checks turned off.",
			Study:   "Security+: digital signatures, integrity against confidentiality, social engineering, incident response.",
			Tell:    "Your card terminal refused new settings because they had been changed by someone who shouldn't have. Your card terminal did its job, and no wrong settings were used. The right ones are back. If anyone asks you to turn off a security check, please call us first.",
			Explain: "The connection was encrypted and the certificate was fine. Why wasn't that enough?",
		},
		breakIt: func(r *run) error {
			if err := r.add(checkoutPart, strings.Replace(syncConf, "https://{old-settings-at}, ", "", 1)); err != nil {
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
			_, err := r.sync()
			return err
		},
		fixed: func(r *run) finding {
			if r.parts[checkoutPart].loaded["settings-key"] != "certs/settings-signer.json" {
				return finding{Name: "The card terminal still refuses settings that nobody signed", Detail: "It would now accept settings from anyone."}
			}
			return r.syncsCleanly(false)
		},
	},
}

// sync presses the card terminal's button.
func (r *run) sync() (steps []pos.SyncStep, err error) {
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(r.till("/api/sync"), "application/json", bytes.NewReader(nil))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return steps, json.NewDecoder(resp.Body).Decode(&steps)
}

// syncsCleanly wants the settings on the first try. With everyServer, each
// server on the checkout's list must answer too, not just the first.
func (r *run) syncsCleanly(everyServer bool) finding {
	f := finding{Name: "The card terminal synchronizes at the first try"}
	steps, err := r.sync()
	switch {
	case err != nil || len(steps) == 0:
		f.Detail = "The card terminal has no server to ask, or has stopped."
	case len(steps) > 1 || !steps[0].OK:
		f.Detail = "It said: " + steps[0].Text
	default:
		f.OK = true
	}
	if !everyServer || !f.OK {
		return f
	}
	for server := range strings.SplitSeq(r.parts[checkoutPart].loaded["settings-servers"], ",") {
		address, err := url.Parse(strings.TrimSpace(server))
		if err != nil || r.place.knock(checkoutPart, address.Host) != opened {
			f.OK, f.Detail = false, "It works now, but the list still holds a server that doesn't answer."
		}
	}
	return f
}
