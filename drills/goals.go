package drills

// SPOILERS: what each drill teaches, and what would catch its fault next time.

import "slices"

// How urgent a complaint is. The rule is on the page: is money or card data
// being lost right now, or can a whole group of customers not pay?
const (
	callNow  = "Now"
	callDay  = "Today"
	callWeek = "This week"
)

// goal is what a learner takes away from one drill or lesson.
type goal struct {
	Can     string   // finishes the sentence "I can"
	Urgent  string   // empty in lessons
	Why     string   // only uses what the complaint says
	Attacks []string // MITRE techniques; empty when it was a mistake
	Rules   []string // PCI DSS requirements
	Role    string   // the NICE work role that does this most
	Alarm   *alarm
}

var goals = map[string]goal{
	"one-sale":           {Can: "follow one card sale through the shop, the payment processor, the switch and the bank"},
	"read-a-message":     {Can: "read an ISO 8583 card message, and tell from it how a card was read and why a sale was refused"},
	"where-the-pin-goes": {Can: "explain how a PIN is checked without anyone seeing it, and compare a key check value", Rules: []string{"3.3.1.3"}},
	"no-answer":          {Can: "explain why a payment with no answer is reversed, and who carries the risk of an offline sale"},
	"follow-the-money":   {Can: "tell authorization, clearing and settlement apart, and sort sales into on-us, them-on-us and us-on-them"},
	"what-a-thief-wants": {Can: "say which card data may be kept, shown and sent, and check a certificate", Rules: []string{"3.3.1", "3.4.1", "3.5.1", "4.2.1"}},
	"one-or-two":         {Can: "tell single message and dual message payments apart, and say when each one is used"},
	"is-it-you":          {Can: "say how a bank makes sure that it is the customer, with a PIN, a tap or 3-D Secure, and who usually pays for fraud"},

	"six-declines": {
		Can:    "read the response code of a declined card, and tell the shop what to do about it",
		Urgent: callNow, Why: "Six customers are waiting at the counter, and one of them may be holding somebody else's card.",
		Role: "support",
	},
	"big-orders": {
		Can:    "find the rule behind a decline that hits every customer, and correct it without taking the protection away",
		Urgent: callNow, Why: "Nobody can place a big order, so the shop is losing its best sales right now.",
		Rules: []string{"6.5.1"}, Role: "support",
	},
	"wrong-kind-of-shop": {
		Can:    "check what a shop's messages say about it, and correct its merchant category code",
		Urgent: callDay, Why: "Most customers can pay, and the others can use another card. But some are turned away every day, and they are told that it is their fault.",
		Rules: []string{"6.5.1"}, Role: "support",
	},

	"only-small-taps": {
		Can:    "tell from a message if a card was tapped or put in, and match the tap limits of a shop and a bank",
		Urgent: callDay, Why: "Everybody can still pay by putting the card in. But the queue gets longer, and some customers leave because they think that their card is broken.",
		Rules: []string{"6.5.1"}, Role: "support",
	},
	"yes-on-the-phone": {
		Can:    "follow the proof of a 3-D Secure confirmation from the shop to the bank",
		Urgent: callNow, Why: "The web shop can't sell anything, and every customer who tries thinks that something is wrong with their card.",
		Rules: []string{"6.5.1"}, Role: "support",
	},

	"nobody-signed-on": {
		Can:    "tell a line that is up from a bank that takes sales, and read a sign-on",
		Urgent: callNow, Why: "Not one sale goes through, so the shop is losing money with every customer.",
		Rules: []string{"6.5.1"}, Role: "network",
		Alarm: &alarm{
			Ask:     "Catch every sign-on that the bank refused.",
			Bad:     `card.type == "0810" && card.code != "00"`,
			Key:     "tcp.stream",
			Example: `card.type == "0810" && card.code != "00"`,
			Why:     "A refused sign-on comes before the first customer is turned away. An alarm on code 91 would work too, but only once somebody is standing at the counter.",
		},
	},
	"only-when-quiet": {
		Can:    "find the rhythm in a fault that comes and goes, and match the clocks at both ends of a line",
		Urgent: callWeek, Why: "A second try works, and nobody loses money. Write down the time whenever it happens, because you will need the pattern.",
		Rules: []string{"6.5.1"}, Role: "network",
	},
	"gone-at-once": {
		Can:    "say from a message type if a sale takes the money or only asks for it",
		Urgent: callDay, Why: "Nobody pays twice and the shop can go on selling. But with every order, one more customer has paid too early.",
		Rules: []string{"6.5.1"}, Role: "support",
	},
	"never-paid": {
		Can:    "find approved sales that were never captured, and capture them in time",
		Urgent: callDay, Why: "The shop can sell, and the money isn't lost yet. But a yes from a bank doesn't last forever, so don't leave it for next week.",
		Rules: []string{"6.5.1"}, Role: "support",
	},

	"all-cards-offline": {
		Can:    "tell a refused connection from a timeout, and find a service on the wrong port",
		Urgent: callNow, Why: "No card reaches the bank, so the whole shop is affected, and every sale the card terminal saves is a risk the shop carries.",
		Rules: []string{"6.5.1"}, Role: "network",
	},
	"bank-running-no-answer": {
		Can:    "prove that a service is dead even though its port is open",
		Urgent: callNow, Why: "Nobody can pay the normal way. Who is to blame can wait, but save the evidence before anyone restarts anything.",
		Role: "network",
	},
	"nothing-changed": {
		Can:    "read a certificate, and find out why a secure connection is refused",
		Urgent: callNow, Why: "Every sale is refused or saved, so the shop can hardly sell.",
		Rules: []string{"4.2.1", "4.2.1.1", "6.5.1"}, Role: "network",
	},
	"one-kind-of-card": {
		Can:    "find a wrong encryption key by comparing key check values",
		Urgent: callNow, Why: "A whole group of customers is turned away at the counter, and \"security violation\" may mean more than a nuisance.",
		Rules: []string{"6.5.1"}, Role: "support",
	},
	"where-is-my-money": {
		Can:    "trace one payment through every log, and prove that a customer got their money back",
		Urgent: callDay, Why: "It is one customer and nothing is broken now. But their money seems to be gone and they are waiting for an answer.",
		Rules: []string{"10.2.1", "10.2.2"}, Role: "support",
	},
	"books-do-not-match": {
		Can:    "reconcile a shop's sales with the bank's, and find the rule that was broken",
		Urgent: callDay, Why: "The loss has happened and doesn't grow while the line is up. The next outage could repeat it, so don't leave it for next week.",
		Attacks: []string{"F1064"}, Rules: []string{"6.5.1", "11.5.2"}, Role: "support",
	},
	"cards-in-plain-sight": {
		Can:    "prove that card data travels unprotected, and encrypt the line at both ends",
		Urgent: callDay, Why: "There is no sign that anyone is reading the cards. But if the auditor is right the door is open, and now people know about it.",
		Attacks: []string{"T1040", "F1011"}, Rules: []string{"4.2.1", "6.5.1"}, Role: "defence",
		Alarm: &alarm{
			Ask:     "Catch every sale whose card number can be read, and nothing else.",
			Bad:     `card.number`,
			Example: `card.number`,
			Why:     "It looks for the thing you are afraid of, not for one card you already know. After the repair it stays silent, which is also your proof that the encryption works.",
		},
	},
	"strange-sales": {
		Can:    "recognise card testing, and let in only checkouts that prove who they are",
		Urgent: callNow, Why: "It is happening while you read this, and every try may give the thieves another working card.",
		Attacks: []string{"F1012", "F1038"}, Rules: []string{"6.5.1", "10.4.1", "12.10.5"}, Role: "response",
		Alarm: &alarm{
			Ask:     "Catch every sale the thieves sent, including the ones where they hit a real card. Leave our own shop's sales alone.",
			Bad:     `card.terminal == "{kiosk}"`,
			Example: `card.terminal != "STORE001"`,
			Why:     "It says what is allowed, and reports everything else, so it also catches the next name the thieves make up. An alarm on code 14 looks good, but it misses the one try that mattered: the one that found a real card.",
		},
	},
	"everything-works": {
		Can:    "find someone sitting in the middle of a connection when nothing seems broken",
		Urgent: callNow, Why: "Nothing looks broken, but cards are being stolen and sold. Silence isn't safety.",
		Attacks: []string{"T1557", "F1016", "F1011"}, Rules: []string{"6.5.1", "11.5.2", "12.10.1"}, Role: "response",
		Alarm: &alarm{
			Ask:     "Catch every sale that is sent anywhere but the bank's real port.",
			Bad:     `tcp.port == {stranger}`,
			Example: `card && tcp.port != {bank}`,
			Why:     "You know where card messages should go, so anything else is an alarm. If you only look for the thief's port, they come back on another one.",
		},
	},
	"only-online-customers": {
		Can:    "find hidden code on a payment page, and tell browsers where the page may send cards",
		Urgent: callNow, Why: "Every customer who pays in the web shop right now may lose another card, and from the outside nobody can see it.",
		Attacks: []string{"F1007.003"}, Rules: []string{"6.4.3", "11.6.1", "6.5.1", "12.10.1"}, Role: "response",
	},
	"settings-refused": {
		Can:    "use a digital signature to show that a file was changed, and turn down unsafe advice",
		Urgent: callDay, Why: "The card terminal still works with its old settings, so nobody is waiting. But a failed security check is never just an annoyance.",
		Attacks: []string{"F1053", "F1066"}, Rules: []string{"6.5.1", "11.5.2", "12.6.3.1"}, Role: "response",
	},
	"someone-elses-shop": {
		Can:    "find a sale in a switch report, and work out what two banks owe each other",
		Urgent: callDay, Why: "Nothing is broken, but a customer is waiting and the finance team has to close its day.",
		Role: "support",
	},
	"turned-away": {
		Can:    "find a wrong route in a card routing table",
		Urgent: callNow, Why: "Every customer of one bank is turned away, in all our shops.",
		Rules: []string{"6.5.1"}, Role: "network",
	},
	"who-said-no": {
		Can:    "tell which company on the way wrote a response code",
		Urgent: callNow, Why: "Every customer of one bank is turned away, and it has been going on since midnight.",
		Rules: []string{"4.2.1", "6.5.1"}, Role: "network",
		Alarm: &alarm{
			Ask:     "Catch every sale that failed because a bank couldn't be reached.",
			Bad:     `card.code == "91"`,
			Example: `card.code == "91"`,
			Why:     "One 91 is a hiccup, and ten in a minute is an outage. A real alarm would count them for each bank, so you know who to call.",
		},
	},
	"after-the-tidy-up": {
		Can:    "tell a firewall from a dead server, and repair a rule without opening the door too wide",
		Urgent: callNow, Why: "The card terminal is red and customers are being sent away. It gets worse with every minute.",
		Rules: []string{"1.2.2", "1.2.5"}, Role: "network",
	},
	"the-spare-line": {
		Can:    "follow a packet in both directions, and make a backup line take over",
		Urgent: callNow, Why: "The shop can hardly sell, and the main cable won't be repaired today.",
		Rules: []string{"1.2.2", "1.2.7"}, Role: "network",
	},
	"back-but-slow": {
		Can:    "find out which road payments take, and send them back to the fast one",
		Urgent: callDay, Why: "Everyone can still pay, so it isn't an outage. But a queue costs sales, and a slower line will soon become one that gives up.",
		Rules: []string{"1.2.2"}, Role: "network",
	},
	"opens-then-hangs": {
		Can:    "prove an MTU black hole with two recordings, and repair it safely",
		Urgent: callNow, Why: "The card terminal is red. That the provider closed the ticket doesn't change who is losing sales.",
		Rules: []string{"1.2.2", "1.2.5"}, Role: "network",
	},
	"the-guest-list": {
		Can:    "test from the wrong side whether two networks are apart, and close the hole",
		Urgent: callDay, Why: "Nobody is known to have used it. But if there is a hole, every guest has it right now, and the assessor comes tomorrow.",
		Attacks: []string{"T1046", "F1053"}, Rules: []string{"1.2.2", "1.3.1", "1.3.3", "11.4.5"}, Role: "defence",
	},
	"the-long-way-round": {
		Can:    "recognise a false route, and make a router ignore it",
		Urgent: callNow, Why: "Somebody may be reading or copying everything the shop sends. Until you know better, treat it as an attack.",
		Attacks: []string{"T1557"}, Rules: []string{"1.2.2", "4.2.1", "12.10.1"}, Role: "response",
	},
	"morning-shift": {
		Can:    "work through a queue of alerts, close the harmless ones with a reason, and pass on the real ones",
		Urgent: callNow, Why: "You don't know yet if one of the six is an attack that is still going on. A quick look at all of them comes before a deep look at one.",
		Attacks: []string{"F1012", "F1053"}, Rules: []string{"6.5.1", "10.4.1", "12.10.5"}, Role: "defence",
		Alarm: &alarm{
			Ask:     "Catch both real alerts, and none of the four harmless ones.",
			Bad:     `card.code == "14"`,
			Example: `card.code == "14"`,
			Why:     "Our own customers put real cards in the machine, so an unknown card is rare and worth a look. Code 51 and 55 happen every day, and an alarm on them would soon be ignored.",
		},
	},
}

// reference is a line of an official list.
type reference struct {
	Name string `json:"name"`
	Link string `json:"link,omitempty"`
}

const fraudSite = "https://ctid.mitre.org/fightfraud"

// Names as MITRE lists them: T numbers in ATT&CK, F numbers in the Fight Fraud
// Framework.
var attacks = map[string]reference{
	"T1040":     {"MITRE ATT&CK T1040, Network Sniffing", "https://attack.mitre.org/techniques/T1040/"},
	"T1046":     {"MITRE ATT&CK T1046, Network Service Discovery", "https://attack.mitre.org/techniques/T1046/"},
	"T1557":     {"MITRE ATT&CK T1557, Adversary-in-the-Middle", "https://attack.mitre.org/techniques/T1557/"},
	"F1007.003": {"MITRE Fight Fraud F1007.003, Malicious JavaScript Injection", fraudSite},
	"F1011":     {"MITRE Fight Fraud F1011, Card Dump Capture", fraudSite},
	"F1012":     {"MITRE Fight Fraud F1012, Card Testing", fraudSite},
	"F1016":     {"MITRE Fight Fraud F1016, Compromise Payment Gateway", fraudSite},
	"F1038":     {"MITRE Fight Fraud F1038, PAN/CVV Generation", fraudSite},
	"F1053":     {"MITRE Fight Fraud F1053, Compromise Point-of-Sale Systems", fraudSite},
	"F1064":     {"MITRE Fight Fraud F1064, Exploit Transaction Processing Gaps", fraudSite},
	"F1066":     {"MITRE Fight Fraud F1066, Bypass Controls", fraudSite},
}

// The numbers are from PCI DSS 4.0.1. The words are ours, and shorter.
var rules = map[string]string{
	"1.2.2":    "approve every change to a firewall or router",
	"1.2.5":    "know why each open port is open",
	"1.2.7":    "check firewall and router settings every six months",
	"1.3.1":    "only let traffic in to card systems that has to be there",
	"1.3.3":    "keep Wi-Fi apart from card systems, except for approved traffic that is needed",
	"2.2.1":    "keep every system set up to a written standard",
	"3.3.1":    "never keep the PIN, card code or full stripe once the bank has answered",
	"3.3.1.3":  "never keep a PIN once the bank has answered, not even a locked one",
	"3.4.1":    "hide most of the card number on screens",
	"3.5.1":    "make stored card numbers unreadable",
	"4.2.1":    "encrypt card numbers on open, public networks, with valid certificates",
	"4.2.1.1":  "keep a list of the keys and certificates you trust",
	"6.4.3":    "approve every script on a payment page, write down why it is there, and make sure that nobody changed it",
	"6.5.1":    "change live systems by a fixed procedure, with approval and a test",
	"10.2.1":   "keep logs that show who did what",
	"10.2.2":   "make each log line say who, what, when, where, and whether it worked",
	"10.4.1":   "look at security logs every day",
	"10.6.1":   "keep all clocks the same",
	"11.4.5":   "have someone try to break out of each separate network every year, and after every change to them",
	"11.5.2":   "get an alarm when important files change",
	"11.6.1":   "get an alarm when the payment page that customers' browsers receive has been changed",
	"12.6.3.1": "train people to recognise tricks and threats",
	"12.10.1":  "have a plan ready for a security incident",
	"12.10.5":  "watch security alerts and respond to them",
}

const rolePages = "https://niccs.cisa.gov/tools/nice-framework/work-role/"

var roles = map[string]reference{
	"network":  {"Network Operations (IO-WRL-004)", rolePages + "network-operations"},
	"support":  {"Technical Support (IO-WRL-007)", rolePages + "technical-support"},
	"defence":  {"Defensive Cybersecurity (PD-WRL-001)", rolePages + "defensive-cybersecurity"},
	"response": {"Incident Response (PD-WRL-003)", rolePages + "incident-response"},
}

// references lists where a drill sits in the official lists.
func (g goal) references() []reference {
	list := []reference{}
	for _, id := range g.Attacks {
		list = append(list, attacks[id])
	}
	for _, number := range g.Rules {
		list = append(list, reference{Name: "PCI DSS " + number + ", " + rules[number]})
	}
	if g.Role != "" {
		role := roles[g.Role]
		role.Name = "Job role: " + role.Name
		list = append(list, role)
	}
	return list
}

// changes reports whether the repair changes a live system, which has to be
// written down.
func (g goal) changes() bool {
	return slices.Contains(g.Rules, "6.5.1") || slices.Contains(g.Rules, "1.2.2")
}

func validCall(level string) bool {
	return slices.Contains([]string{callNow, callDay, callWeek}, level)
}
