package drills

// SPOILERS: faults and answers of the network cases. They break the two routers
// and the providers, so they only run where every part has its own machine.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	falseRoute  = "10.70.1.0/25"
	narrowRoute = "10.70.1.0/25"
	shopRoute   = "10.50.10.0/24"
	bankRoute   = "10.70.2.0/24"
	narrowLine  = 1400 // bytes; a normal line carries 1500
	guestPort   = 8080
)

// Answers that come back in more than one case.
const (
	shopLoses     = "The shop"
	companyLoses  = "The payment processor"
	bankLoses     = "The issuing bank"
	providerLoses = "The internet provider"
	bigOrBankPIN  = "People with a big sale, or with a card whose PIN only the bank can check"
)

// linuxHints replace the hints that only fit a Cisco router. Most hints about
// routes fit both, because FRR takes the same commands.
var linuxHints = map[string]map[int]string{
	"after-the-tidy-up": {
		2: "They pass the provider, but never arrive at the payment processor. Only one machine stands between those two. Get on it: `ssh root@pay-edge`",
		3: "Look at what its firewall lets through: `nft list chain ip lab CHECKOUT-TO-GATEWAY`. Compare the ports with the gateway line in settings/checkout.conf.",
		4: "Type `nano /etc/nftables.conf`, find CHECKOUT-TO-GATEWAY, and change the wrong port to {company}. Save the file, then load it: `nft -f /etc/nftables.conf`",
	},
	"back-but-slow": {
		3: "The router compares local preference before the length of the path, and it never looks at speed. The higher one wins. Find who sets it: `ssh store-edge show running-config bgpd`. The word to look for is PREFER.",
		4: "Go to the shop's router with `ssh store-edge`. There, type `configure terminal`, `router bgp 65010`, `address-family ipv4`. Take it away from B with `no neighbor 198.51.100.2 route-map PREFER in`, give it to A with `neighbor 203.0.113.2 route-map PREFER in`, then `end`.",
	},
	"opens-then-hangs": {
		3: "The provider's router tells the card terminal to send smaller packets, but the card terminal never hears it. Ask the shop's router what it lets in: `ssh root@store-edge nft list chain ip lab FROM-INTERNET`. The last line counts everything it threw away. Make a sale, look again, and see the number grow.",
		4: "Two good repairs, and one is enough. Type `ssh root@store-edge`, then `nano /etc/nftables.conf`, and add a first line to the chain FROM-INTERNET. Let the message in: `icmp code frag-needed accept`. Or make the card terminal send smaller packets from the start: `tcp flags & syn == syn tcp option maxseg size set 1360`. Then load it: `nft -f /etc/nftables.conf`",
	},
	"the-guest-list": {
		3: "The shop's router should keep the two networks apart. Read its rules: `ssh root@store-edge nft list ruleset`. The guests' rules are in FROM-GUEST, and the answers from the card terminal pass FROM-CHECKOUT.",
		4: "Type `ssh root@store-edge`, then `nano /etc/nftables.conf`. Remove the line in FROM-GUEST that lets them in, and the one in FROM-CHECKOUT that lets the answers out. Then load it: `nft -f /etc/nftables.conf`. Test again from the guest's laptop, because that is your proof.",
	},
}

// guestRuleLeft reports whether the shop's router still lets the card terminal's page
// answer somebody on another network.
func (m *machines) guestRuleLeft() (bool, error) {
	rules, err := m.firewall(storeEdge, "FROM-CHECKOUT", "chain ip lab FROM-CHECKOUT")
	return allowsPage(rules), err
}

// firewall reads a router's rules: one access list from Cisco, or a part of the
// nftables rules from Linux.
func (m *machines) firewall(router, cisco, linux string) (string, error) {
	if m.docker {
		return m.on("root@"+router, "nft list "+linux)
	}
	return m.on(router, "show ip access-lists "+cisco)
}

// letsThrough finds a rule that accepts packets.
var letsThrough = regexp.MustCompile(`\bpermit\b|\baccept\b`)

// These chains on pay-edge don't decide who reaches the payment processor.
var otherChains = []string{"GATEWAY-TO-BANK", "TO-ROUTER", "FROM-ROUTER", "TO-PROVIDER", "ROUTES"}

// The doors that the payment processor opens for shops, as Cisco and Linux write
// them. Answers to an allowed connection may pass too.
var rightDoors = []*regexp.Regexp{
	regexp.MustCompile(`permit tcp .*host 10\.70\.1\.10 eq 8443 (log |log-input )?(\(|$)`),
	regexp.MustCompile(`permit tcp .*host 10\.70\.1\.20 eq 8445 (log |log-input )?(\(|$)`),
	regexp.MustCompile(`ip daddr 10\.70\.1\.10 (.* )?tcp dport 8443 |tcp dport 8443 (.* )?ip daddr 10\.70\.1\.10 `),
	regexp.MustCompile(`ip daddr 10\.70\.1\.20 (.* )?tcp dport 8445 `),
	regexp.MustCompile(`ct state (established|related|established,related) `),
}

// extraDoor returns the first rule that lets in more than the shops need.
func extraDoor(rules string) string {
	chain := ""
	for line := range strings.Lines(rules) {
		line = strings.TrimSpace(line) + " "
		if name, ok := strings.CutPrefix(line, "chain "); ok {
			chain, _, _ = strings.Cut(name, " ")
			continue
		}
		if !letsThrough.MatchString(line) || slices.Contains(otherChains, chain) {
			continue
		}
		if !slices.ContainsFunc(rightDoors, func(door *regexp.Regexp) bool { return door.MatchString(line) }) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// allowsPage looks for the card terminal's port in a line that lets packets through. A
// line that forbids it is fine.
func allowsPage(rules string) bool {
	for line := range strings.Lines(rules) {
		cisco := strings.Contains(line, "permit ") && strings.Contains(line, fmt.Sprint("eq ", guestPort))
		linux := strings.Contains(line, "accept") && strings.Contains(line, fmt.Sprint("sport ", guestPort))
		if cisco || linux {
			return true
		}
	}
	return false
}

func pick(title, ask string, choices ...string) question {
	return question{Title: title, Ask: ask, Choices: choices}
}

// pickAfter is pick with something to do first.
func pickAfter(first, title, ask string, choices ...string) question {
	q := pick(title, ask, choices...)
	q.Do = []string{first}
	return q
}

var whoLoses = []string{shopLoses, companyLoses, bankLoses, providerLoses}

// machines gives a network case its routers.
func (r *run) machines() *machines { return r.place.(*machines) }

// lineDrops waits until the card terminal notices that its line has gone.
func (r *run) lineDrops() error {
	if !until(30*time.Second, func() bool { return !r.online() }) {
		return errors.New("the fault didn't show itself. Start the drill again")
	}
	return nil
}

// smallAndBig makes the sales a shop makes while its line is down.
func (r *run) smallAndBig() error {
	for _, sale := range []struct {
		card  string
		cents int64
	}{{"approve", between(800, 2900)}, {"bankpin", between(800, 2900)}, {"approve", between(6100, 9900)}} {
		if _, err := r.sell(sale.card, sale.cents); err != nil {
			return err
		}
	}
	return nil
}

var networkCases = []drill{
	{
		id: "after-the-tidy-up", title: "After the tidy-up", track: "The network", level: "Easy", network: true,
		complaint: "The payment processor tidied up its firewall last night. This morning our card terminal has a red light, and I'm sending customers away. They showed me that their server is running, and it is. So why can't we reach it?",
		questions: []question{
			pickAfter("Try to reach the payment processor from the shop's own machine. [[terminal]]", "Where do the packets stop?", "Which machine throws the shop's packets away?", checkoutPart, storeEdge, payEdge, companyPart),
			{Title: "Which door is shut?", Ask: "Which port on the payment processor does the card terminal need, but can't reach?"},
			pick("Who was hit?", "Who couldn't pay at all while the light was red?", "Nobody, every sale was saved", bigOrBankPIN, "Everybody"),
			pick("Who carries the risk?", "The card terminal saved some sales to send later. Who loses the money if the bank then says no?", whoLoses...),
		},
		hints: []string{
			"Ask from the shop's own machine: `ssh checkout nc -vz -w 5 {company-host} {company}`. A refusal comes at once, and means that you reached the machine. Silence means that something on the way threw your packet away.",
			"Now find out how far the packets get. Choose a machine next to Recorded at, and open its packets with the filter `tcp.port == {company}`. Start at the shop and walk towards the payment processor.",
			"They pass the provider, but never arrive at the payment processor. Only one machine stands between those two. Get on it: `ssh pay-edge`",
			"Look at what its firewall lets through: `show ip access-lists CHECKOUT-TO-GATEWAY`. Compare the ports with the gateway line in settings/checkout.conf.",
			"Type `configure terminal`, then `ip access-list extended CHECKOUT-TO-GATEWAY`. Put `no` in front of the wrong line to remove it, and type it again with port {company}. Finish with `end`.",
		},
		learned: learned{
			Cause:   "The tidy-up left a typing mistake in the firewall: it let the shops in on port 8343 instead of 8443. The server was healthy, but nobody could reach it.",
			Work:    "\"Our server is running\" and \"our customers can reach it\" are two different facts. A firewall that throws packets away in silence looks the same as a dead line, so test from the customer's side after every change, and write down how to undo it before you start.",
			Study:   "CCNA: extended access lists, zone-based firewalls. Security+: change management, implicit deny.",
			Tell:    "The payment processor's firewall blocked your card terminal after last night's change. It was a typing mistake, and it is corrected. While the light was red, your card terminal saved small sales. They are being sent now, and we will tell you if the bank turns any of them down.",
			Explain: "How do you tell a closed port from a firewall, when all you have is the shop's side?",
		},
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			r.answers = []string{payEdge, fmt.Sprint(r.ports.Company), bigOrBankPIN, shopLoses}
			if err := r.machines().rules(payEdge, "s/dport 8443/dport 8343/", "ip access-list extended CHECKOUT-TO-GATEWAY",
				"no permit tcp any host 10.70.1.10 eq 8443", "permit tcp any host 10.70.1.10 eq 8343", "do clear zone-pair inspect session"); err != nil {
				return err
			}
			if err := r.lineDrops(); err != nil {
				return err
			}
			return r.smallAndBig()
		},
		fixed: func(r *run) finding {
			f := finding{Name: "The firewall still keeps everything else out"}
			// Nobody announces the banks' network, but a stranger can still try it.
			if _, err := r.machines().on(internet, "ip route replace "+bankRoute+" via 198.51.100.6 dev eth1"); err != nil {
				f.Detail = err.Error()
				return f
			}
			defer r.machines().on(internet, "ip route del "+bankRoute)
			// Ports next to the right one show a rule that opens too many.
			err := everywhere([]string{"10.70.1.10:22", "10.70.1.10:8343", "10.70.1.10:8442", "10.70.1.10:8444", "10.70.2.10:5001"}, func(door string) error {
				if answer := r.place.knock(internet, door); answer != silent {
					return fmt.Errorf("%s: %s", door, answer)
				}
				return nil
			})
			if err != nil {
				f.Detail = "The shop is back, but now strangers on the internet can reach more than the payment port."
				return f
			}
			rules, err := r.machines().firewall(payEdge, "CHECKOUT-TO-GATEWAY", "table ip lab")
			if err != nil {
				f.Detail = err.Error()
				return f
			}
			if rule := extraDoor(rules); rule != "" {
				f.Detail = "The shop is back, but this rule seems to let in more than the shops need: " + rule
				return f
			}
			f.OK = true
			return f
		},
	},
	{
		id: "the-spare-line", title: "The spare line", track: "The network", level: "Medium", network: true,
		complaint: "A construction crew cut our main internet cable this morning. We pay for a second line for exactly this day! But the card terminal has been red ever since. The second provider says that its line is up, and it is.",
		questions: []question{
			pickAfter("The main line can't be repaired from here. Find out why the second one doesn't help. [[terminal]]", "How far does it get?", "How far does the card terminal's first packet get?", "It never leaves the shop", "It is lost at provider B",
				"It reaches the payment processor, but the answer can't find its way back"),
			{Title: "What does the router say?", Ask: "Which network does the shop's router announce to provider B? Write it like 192.0.2.0/24. If it is blocked, write the one that the filter allows."},
			pick("What does the customer see?", "A customer wants to pay $62.00 with the everyday card while the light is red. What happens?", "The card terminal saves the sale for later",
				"The card terminal turns it away, because it is over the limit", "The backup line carries it"),
			{Title: "How bad can it get?", Ask: "How much can the shop lose at most on offline sales, before the card terminal stops saving them? In dollars."},
		},
		hints: []string{
			"Look at the main line first, and leave it: the digger is real, and you can't repair a cable from here. The question is why the second line doesn't help. Make a sale, then see how far its packets get: choose a machine next to Recorded at, and open the packets with the filter `tcp.port == {company}`. Start at the shop.",
			"Two routers can only talk if each knows the way to the other. Look at both: `ssh store-edge show ip route 10.70.1.10` and `ssh pay-edge show ip route 10.50.10.10`",
			"One of them has never heard of the shop. A router only knows what others announce to it. See what the shop announces to provider B: `ssh store-edge show ip bgp neighbors 198.51.100.2 advertised-routes`",
			"Nothing. A filter decides what may be announced: `ssh store-edge \"show running-config | include prefix-list\"`. Compare the list that provider A gets with the one that provider B gets.",
			"Go to the shop's router with `ssh store-edge`. There, type `configure terminal`, `router bgp 65010`, `address-family ipv4`, then `neighbor 198.51.100.2 prefix-list OURS out` and `end`. Then `clear ip bgp * soft out` sends it at once.",
			"Two questions are about sales that the card terminal saves for later. While the light is red, try the $62.00 sale on the card terminal. The limits are in settings/checkout.conf.",
		},
		learned: learned{
			Cause:   "The filter on the backup line held a typing mistake: it announced 10.50.1.0/24, which doesn't exist, instead of 10.50.10.0/24. Packets left the shop and arrived, but nobody knew the way back. While the main line worked, nobody could notice.",
			Work:    "A backup that was never tested is only a hope. Pull the main line on purpose, on a quiet morning, and make a card payment. \"The line is up\" is the provider's test. \"A card gets approved\" is yours.",
			Study:   "CCNA: routing in both directions, BGP announcements, prefix lists. Security+: high availability, failover tests.",
			Tell:    "Your backup line was working, but a mistake in your router meant the answers couldn't find their way back to you. That is repaired, and you are selling over the backup line now. The main cable is still being repaired. We will test the backup line with a real payment every three months.",
			Explain: "Why can a packet arrive safely, and the connection still fail?",
		},
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			r.answers = []string{"It reaches the payment processor, but the answer can't find its way back", "10.50.1.0/24",
				"The card terminal turns it away, because it is over the limit", "200"}
			if err := r.machines().configure(storeEdge, "ip prefix-list BACKUP seq 5 permit 10.50.1.0/24", "router bgp 65010", "address-family ipv4",
				"neighbor 198.51.100.2 prefix-list BACKUP out", "do clear ip bgp * soft out"); err != nil {
				return err
			}
			// A provider knows the way to its own customer. Without this, Linux
			// throws the shop's packets away at provider B, because it doesn't
			// trust a sender that it couldn't answer.
			if _, err := r.machines().on(providerB, "ip route replace "+shopRoute+" via 198.51.100.1 dev eth0"); err != nil {
				return err
			}
			if _, err := r.machines().on(providerA, "ip link set eth0 down; ip link set eth1 down"); err != nil {
				return err
			}
			if err := r.lineDrops(); err != nil {
				return err
			}
			return r.smallAndBig()
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Provider B only hears about the shop's own network"}
			out, err := r.machines().on(providerB, "vtysh -c 'show bgp ipv4 unicast neighbors 198.51.100.1 routes json'")
			var heard struct{ Routes map[string]any }
			f.OK = err == nil && json.Unmarshal([]byte(out), &heard) == nil && len(heard.Routes) == 1 && heard.Routes[shopRoute] != nil
			if !f.OK {
				f.Detail = "The shop should announce 10.50.10.0/24 and nothing else."
			}
			return f
		},
	},
	{
		id: "back-but-slow", title: "Back, but slow", track: "The network", level: "Medium", network: true,
		complaint: "The main internet line has been back since noon, and provider A showed us that it's fast. But every card still takes about a second, and yesterday it was instant. The queue is getting longer.",
		questions: []question{
			pickAfter("[[till]] Make a sale, and count the seconds.", "Which way does it go?", "Which line carries the payments now?", "Provider A, the main line", "Provider B, the backup line", "Both, in turns"),
			pick("Why this one?", "Both lines work. What made the shop's router choose this one?", "It is the faster line", "A higher local preference", "The other line isn't announced"),
			pick("Who was hit?", "Who couldn't pay?", "Nobody. Every sale went through, only slowly", bigOrBankPIN, "Everybody"),
			pick("Who carries the risk?", "It gets worse, and the card terminal gives up before the bank's yes arrives. Who loses if the card terminal then simply charges the card again?",
				"The customer, who may pay twice", companyLoses, "Nobody, because no answer means no"),
		},
		hints: []string{
			"Measure before you blame anyone. Make a sale and look at the time between question and answer. In Wireshark the filter `tcp.analysis.ack_rtt > 0.3` shows every answer that took long.",
			"Provider A is telling the truth about its line. So ask the shop's router whether it uses that line: `ssh store-edge show ip route 10.70.1.10`",
			"The two providers are 203.0.113.2 (A, main) and 198.51.100.2 (B, backup). See both offers side by side, and which one won: `ssh store-edge show ip bgp 10.70.1.0`",
			"The router compares local preference before the length of the path, and it never looks at speed. The higher one wins. Find who sets it: `ssh store-edge \"show running-config | section router bgp\"`. The word to look for is PREFER.",
			"Go to the shop's router with `ssh store-edge`. There, type `configure terminal`, `router bgp 65010`, `address-family ipv4`. Take it away from B with `no neighbor 198.51.100.2 route-map PREFER in`, give it to A with `neighbor 203.0.113.2 route-map PREFER in`, then `end`. The router acts on it after about half a minute.",
		},
		learned: learned{
			Cause:   "During the outage someone told the router to prefer the backup line, and nobody told it to go back. The main line was fine but unused, while every payment took the slow road.",
			Work:    "Most outages end with a workaround, and a workaround that nobody removes is the start of the next complaint. Write down every emergency change, with a name and a date for undoing it. And measure what the customer feels, which is the time to an approval, not the speed of a line.",
			Study:   "CCNA: BGP path choice, local preference, latency. Security+: incident recovery, lessons learned.",
			Tell:    "Your main line was repaired, but your router kept using the slow backup line because of a setting from the outage. It is back on the main line, and payments are as quick as before. No sale was lost, and no customer was charged twice.",
			Explain: "Why does a router happily choose the slower of two lines?",
		},
		happen: func(r *run) error {
			r.answers = []string{"Provider B, the backup line", "A higher local preference", "Nobody. Every sale went through, only slowly", "The customer, who may pay twice"}
			if _, err := r.machines().on(providerB, "tc qdisc add dev eth1 root netem delay 700ms"); err != nil {
				return err
			}
			if err := r.machines().configure(storeEdge, "router bgp 65010", "address-family ipv4", "no neighbor 203.0.113.2 route-map PREFER in",
				"neighbor 198.51.100.2 route-map PREFER in"); err != nil {
				return err
			}
			if err := r.machines().choose(); err != nil {
				return err
			}
			if !until(20*time.Second, func() bool { return r.machines().route() == backupLine }) {
				return errors.New("the fault didn't show itself. Start the drill again")
			}
			if err := r.restart(checkoutPart); err != nil { // open lines would hide the slow start
				return err
			}
			if !until(20*time.Second, r.online) {
				return errors.New("the card terminal didn't come back. Start the drill again")
			}
			return r.normalDay(4)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Payments are fast again, and the backup line is ready"}
			began := time.Now()
			_, err := r.sell("approve", 100)
			took := time.Since(began)
			switch {
			case err != nil || took > 600*time.Millisecond:
				f.Detail = fmt.Sprintf("A sale still takes %.1f seconds. If you have just changed the router, give it half a minute.", took.Seconds())
			case r.machines().route() != mainLine:
				f.Detail = "The shop's payments don't use the main line."
			case !r.machines().backupReady():
				f.Detail = "The main line carries the payments, but the backup line can't take over any more."
			default:
				f.OK = true
			}
			return f
		},
	},
	{
		id: "opens-then-hangs", title: "It connects, then nothing", track: "The network", level: "Hard", network: true,
		complaint: "Provider A worked on its network last night, and our card terminal has been red since. They tested everything this morning: their ping gets through and the port opens. So they closed our ticket. But we still can't take a card!",
		questions: []question{
			{Title: "How much fits through?", Do: []string{"The provider's tests passed, so look at what happens **after** the connection opens. [[packets]]"}, Ask: "How many bytes can one packet on provider A's line have now?"},
			pick("Who hides the evidence?", "Provider A does send a message about it. Which machine throws that message away?", checkoutPart, storeEdge, payEdge, companyPart),
			pick("Why did their test pass?", "Why did the provider's own test pass?", "They tested another line", "Their test packets were small", "Pings always get through"),
			pick("Who was hit?", "Who couldn't pay during the fault?", "Nobody, every sale was saved", bigOrBankPIN, "Everybody"),
			pick("Who carries the risk?", "The card terminal saved a $12.00 sale during the fault. Who carries the risk until the bank has seen it?", whoLoses...),
		},
		hints: []string{
			"Believe the provider, and look at what happens after the port opens. Get the packets recorded at the checkout, and follow one connection: right-click a packet, then Follow, TCP Stream.",
			"The connection opens, and then the card terminal sends the same packet again and again (`tcp.analysis.retransmission`). Look at the size of the packets that need sending again, and of the ones that got through.",
			"Only big packets disappear. Now look at the same moment recorded at provider-a, with the filter `icmp`. Open the message and read what it asks for.",
			"The provider's router tells the card terminal to send smaller packets, but the card terminal never hears it. Ask the shop's router what it lets in: `ssh store-edge show ip access-lists FROM-INTERNET`. The last line counts everything it threw away. Make a sale, look again, and see the number grow.",
			"Two good repairs, and one is enough. Both start on the shop's router: `ssh store-edge`, then `configure terminal`. Let the message in: `ip access-list extended FROM-INTERNET`, then `5 permit icmp any any packet-too-big`. Or make both sides send smaller packets from the start: `interface GigabitEthernet1`, then `ip tcp adjust-mss 1360`.",
		},
		learned: learned{
			Cause:   "Since the provider's work, its line carries packets of at most 1400 bytes instead of 1500. Small ones got through, so ping and the port test passed. The first big packet of every secure connection was lost. The provider's router said so each time, but our own router blocked the message.",
			Work:    "This is a classic: it connects, then hangs. Engineers call it an MTU black hole. It often comes from blocking all ICMP \"to be safe\". A good firewall blocks what it doesn't need, and lets in the few messages that keep connections alive. Send the provider the packet itself, and the ticket opens again.",
			Study:   "CCNA: MTU, MSS, ICMP type 3 code 4. Security+: why blocking all ICMP breaks things.",
			Tell:    "Since last night, your provider's line only takes smaller packets, and your router ignored the messages about it. We changed your router so that payments fit through. You can sell normally. We have sent the provider the proof and asked them to restore the line.",
			Explain: "A ping works and the port opens, but the page never loads. What do you suspect, and how do you prove it?",
		},
		happen: func(r *run) error {
			if err := r.normalDay(2); err != nil {
				return err
			}
			r.answers = []string{fmt.Sprint(narrowLine), storeEdge, "Their test packets were small", bigOrBankPIN, shopLoses}
			if _, err := r.machines().on(providerA, fmt.Sprintf("ip route replace %s via 203.0.113.6 dev eth1 mtu lock %d", narrowRoute, narrowLine)); err != nil {
				return err
			}
			// One of the repairs lets the checkout learn the smaller size, and its
			// route remembers that for ten minutes. A new route doesn't know it.
			if _, err := r.machines().on(checkoutPart, "ip route del default; ip route add default via 10.50.10.1"); err != nil {
				return err
			}
			if err := r.restart(checkoutPart); err != nil { // a line that is already open keeps working
				return err
			}
			if err := r.lineDrops(); err != nil {
				return err
			}
			return r.smallAndBig()
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Payments use the main line, and strangers still can't get in"}
			switch {
			case r.machines().route() != mainLine:
				f.Detail = "You went around the fault. That is fine for an hour, but the shop pays for this line."
			case r.place.knock(internet, "10.50.10.10:8080") != silent:
				f.Detail = "The card terminal is back, but now the internet can reach it."
			default:
				f.OK = true
			}
			return f
		},
	},
	{
		id: "the-guest-list", title: "Ask the guest", track: "The network", level: "Medium", network: true,
		complaint: "Nothing is broken. But a security assessor comes tomorrow. She wants proof that a guest on our Wi-Fi can't reach anything that handles card payments. Of course they can't! Can you show me that on paper?",
		questions: []question{
			{Title: "Which door is open?", Do: []string{"Sit down where a guest sits, and try what a guest could try. [[terminal]]"}, Ask: "Which port on the card terminal could a guest open?"},
			pick("What could happen?", "What could a guest do there?", "Nothing, it asks for a password", "Look at the shop's sales, and make new ones", "Read every customer's full card number"),
			pick("Who was hit?", "Who couldn't pay because of this?", "Nobody. That is why nobody noticed", bigOrBankPIN, "Guests on the Wi-Fi"),
			pick("Whose job is it?", "Whose job is it to keep guests away from the card terminal, and to prove it?", whoLoses...),
		},
		hints: []string{
			"Don't ask the manager, ask the guest. You can sit down at the guest's laptop: `ssh guest-wifi`",
			"Knock on doors from there. `nc -vz -w 2 10.50.10.10 22` tries port 22 on the card terminal. Try the ports you know: {till}, {company}, {bank}.",
			"One of them opens. See what is behind it, still on the guest's laptop: `wget -qO- http://10.50.10.10:{till}/api/sales`. Then type `exit` to go back to the desk, open the card terminal yourself, and think like a guest.",
			"The shop's router should keep the two networks apart. Read its rules: `ssh store-edge show ip access-lists`. The guests' rules are in FROM-GUEST, and the answers from the card terminal pass FROM-CHECKOUT.",
			"Go to the shop's router with `ssh store-edge`. There, type `configure terminal`, `ip access-list extended FROM-GUEST`, then `no` and the number of the line that lets them in. Do the same for the answers in FROM-CHECKOUT. Test again from the guest's laptop, because that is your proof.",
		},
		learned: learned{
			Cause:   "Two forgotten rules in the shop's router let the guest Wi-Fi open the card terminal's page. A guest could read the shop's sales, and even make one. Nothing failed, so nobody complained.",
			Work:    "Keeping networks apart is called segmentation, and an assessor doesn't accept \"of course\". The proof is a test from the wrong side: sit where the guest sits, try every door, and keep the result. Repeat it after every change. Old rules with no owner are where guests get in.",
			Study:   "CCNA: access lists, VLANs, reading rules in order. Security+: segmentation, least privilege, penetration tests.",
			Tell:    "We tested it, and a guest could open your card terminal's page. It showed sales, but no full card numbers. We have closed it and tested again from the guest Wi-Fi: nothing opens now. The assessor should hear both results from us, with the date, before they ask.",
			Explain: "How do you prove that two networks are really apart?",
		},
		happen: func(r *run) error {
			if err := r.normalDay(3); err != nil {
				return err
			}
			r.answers = []string{fmt.Sprint(guestPort), "Look at the shop's sales, and make new ones", "Nobody. That is why nobody noticed", shopLoses}
			if err := r.machines().rules(storeEdge, `/chain FROM-GUEST {/a ip daddr 10.50.10.10 tcp dport 8080 counter accept
/chain FROM-CHECKOUT {/a ip saddr 10.50.10.10 tcp sport 8080 tcp flags \& (ack | rst) != 0 counter accept`,
				"ip access-list extended FROM-GUEST", "5 permit tcp any host 10.50.10.10 eq 8080",
				"ip access-list extended FROM-CHECKOUT", "5 permit tcp host 10.50.10.10 eq 8080 any established"); err != nil {
				return err
			}
			if r.place.knock(guestWifi, "10.50.10.10:8080") != opened {
				return errors.New("the fault didn't show itself. Start the drill again")
			}
			return nil
		},
		fixed: func(r *run) finding {
			f := finding{Name: "A guest reaches the router, and nothing that handles cards"}
			for _, door := range []string{"10.50.10.10:8080", "10.50.10.10:22", "10.99.0.10:8080", "10.70.1.10:8443", "10.70.2.10:5001"} {
				switch r.place.knock(guestWifi, door) {
				case silent:
				case untried:
					f.Detail = "The test from the guest's laptop didn't work. Is that machine running?"
					return f
				default:
					f.Detail = "From the guest Wi-Fi, " + door + " still answers."
					return f
				}
			}
			// Half a repair stops the answers, while the guest's packets still arrive.
			arrived, err := r.machines().arrives(checkoutPart, "10.50.30.0/24", func() { r.place.knock(guestWifi, "10.50.10.10:8080") })
			if err != nil {
				f.Detail = err.Error()
				return f
			}
			if arrived {
				f.Detail = "The guest gets no answer, but the packets still reach the card terminal. Close the way in, not only the way back."
				return f
			}
			if left, err := r.machines().guestRuleLeft(); err != nil || left {
				f.Detail = "The guests are out. But the rule that lets the card terminal answer them is still in FROM-CHECKOUT, and nobody needs it now."
				return f
			}
			if _, err := r.machines().on(guestWifi, "ping -c 2 -W 2 10.50.30.1"); err != nil {
				f.Detail = "The guests have lost their Wi-Fi."
				return f
			}
			f.OK = true
			return f
		},
	},
	{
		id: "the-long-way-round", title: "The long way round", track: "The network", level: "Hard", network: true,
		complaint: "All your payments work. But since last night, your sales reach us through your backup provider, although your main line is fine. Did you do that on purpose?",
		questions: []question{
			{Title: "What do they claim?", Do: []string{"Check what she says first. Which way do your sales really take? [[terminal]]"}, Ask: "Which network does the false announcement claim? Write it like 192.0.2.0/24."},
			{Title: "Who claims it?", Ask: "Which AS number does it come from?"},
			pick("Why did our router believe it?", "Our router prefers the main line. Why did it believe this one?", "The main line was down", "The backup line is faster", "The most exact route always wins"),
			pick("What could they see?", "Could someone on that road read the card numbers?", "Yes, every one of them", "No. The card terminal encrypts them, and checks who it is talking to", "Only the last four digits"),
			pick("Who carries the risk?", "They could still throw the packets away whenever they like. Who loses then?", whoLoses...),
		},
		hints: []string{
			"Start with the claim: do our payments really take the backup line? `ssh store-edge show ip route 10.70.1.10`",
			"They do. Now list every route the shop's router knows to the payment processor: `ssh store-edge show ip bgp`. Count the lines that start with 10.70.1, and look closely at the number after the slash.",
			"Two announcements cover the same address. One is for a smaller piece, so it is more exact, and a router always believes the most exact one. The last number in the Path column says whose network it comes from.",
			"You can't stop someone else from announcing it. You can stop believing it: a filter on what the providers may tell us. The payment processor's real network is 10.70.1.0/24, exactly.",
			"Go to the shop's router with `ssh store-edge`. There, type `configure terminal`, `ip prefix-list THEIRS permit 10.70.1.0/24`, `router bgp 65010`, `address-family ipv4`, `neighbor 198.51.100.2 prefix-list THEIRS in`, and the same for 203.0.113.2. Then `end` and `clear ip bgp * soft in`.",
		},
		learned: learned{
			Cause:   "Provider B's network announced 10.70.1.0/25, a piece of the payment processor's network that isn't theirs. The most exact route wins, so our payments went to them first. They passed them on, and everything seemed fine.",
			Work:    "This is a route hijack, or a route leak if it was a mistake, and from outside you can't tell which. It is real: in April 2017, traffic for Visa and Mastercard services went through a Russian telecom for some minutes, and it was never settled why. Filter what your providers tell you, ask them to use signed routes (RPKI), and watch your own network from outside.",
			Study:   "CCNA: longest prefix match, BGP. Security+: on-path attacks, route security, why TLS checks who is on the other side.",
			Tell:    "Your payments took a road that they shouldn't have, because another network claimed the payment processor's address. Card numbers were encrypted the whole way, so they couldn't be read. Your router now ignores that claim. We are asking the provider to explain it, and we keep the evidence.",
			Explain: "Traffic went through a stranger's network. What could they do, and what couldn't they?",
		},
		happen: func(r *run) error {
			r.answers = []string{falseRoute, "65102", "The most exact route always wins", "No. The card terminal encrypts them, and checks who it is talking to", shopLoses}
			if _, err := r.machines().on(providerB, "ip route replace "+falseRoute+" via 198.51.100.6 dev eth1 && "+
				"vtysh -c 'configure terminal' -c 'ip prefix-list HIDE seq 5 deny "+falseRoute+"' -c 'ip prefix-list HIDE seq 10 permit any' "+
				"-c 'router bgp 65102' -c 'address-family ipv4 unicast' -c 'neighbor 198.51.100.6 prefix-list HIDE out' -c 'network "+falseRoute+"'"); err != nil {
				return err
			}
			if !until(30*time.Second, func() bool { return r.machines().route() == backupLine }) {
				return errors.New("the fault didn't show itself. Start the drill again")
			}
			return r.normalDay(4)
		},
		fixed: func(r *run) finding {
			f := finding{Name: "Payments take the main line, and the backup line is ready"}
			switch {
			case r.machines().route() != mainLine:
				f.Detail = "The shop's router still believes the false announcement."
			case !r.machines().backupReady():
				f.Detail = "The false route is gone, but so is the real one: the backup line can't take over any more."
			default:
				f.OK = true
			}
			return f
		},
	},
}
