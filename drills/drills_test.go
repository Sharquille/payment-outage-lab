package drills

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"payment-outage-lab/pos"
)

// repairs is what a learner has to do in each drill.
var repairs map[string]func(*run) error

func init() {
	repairs = map[string]func(*run) error{
		"all-cards-offline": func(r *run) error { // the last hint only corrects the port
			host, _, err := net.SplitHostPort(r.parts[companyPart].loaded["bank"])
			if err != nil {
				return err
			}
			return r.change(companyPart, "bank", net.JoinHostPort(host, fmt.Sprint(r.ports.Bank)))
		},
		"six-declines":           func(*run) error { return nil }, // only needs the answers
		"big-orders":             func(r *run) error { return r.change(bankPart, "sale-limit", "5000.00") },
		"wrong-kind-of-shop":     func(r *run) error { return r.change(companyPart, "merchant-category", "5411") },
		"only-small-taps":        func(r *run) error { return r.change(checkoutPart, "tap-limit", r.facts["limit"]+".00") },
		"yes-on-the-phone":       func(r *run) error { return r.change(companyPart, "customer-proof", "pass-on") },
		"bank-running-no-answer": func(r *run) error { return r.restart(bankPart) },
		"nobody-signed-on":       func(r *run) error { return r.change(companyPart, "sign-on", r.facts["member"]) },
		"only-when-quiet":        func(r *run) error { return r.change(companyPart, "echo-test-every", "5s") },
		"gone-at-once":           func(r *run) error { return r.change(companyPart, "credit-cards", "two-messages") },
		"never-paid":             func(r *run) error { return r.change(companyPart, "capture-every", "24h") },
		"nothing-changed": func(r *run) error {
			for _, name := range []string{"certs/gateway-a.pem", "certs/gateway-b.pem", "certs/gateway-c.pem"} {
				if err := r.change(companyPart, "cert", name); err != nil {
					return err
				}
				if until(5*time.Second, r.online) {
					return nil
				}
			}
			return nil
		},
		"one-kind-of-card":   func(r *run) error { return r.change(bankPart, "settings", "certs/bank.json") },
		"where-is-my-money":  func(*run) error { return nil }, // only needs the answers
		"books-do-not-match": func(r *run) error { return r.change(checkoutPart, "offline-sale-limit", "50.00") },
		"cards-in-plain-sight": func(r *run) error {
			if err := r.set(bankPart, "cert", "certs/bank.pem"); err != nil {
				return err
			}
			if err := r.change(bankPart, "key", "certs/bank-key.pem"); err != nil {
				return err
			}
			return r.change(companyPart, "bank-ca", "certs/ca.pem")
		},
		"strange-sales":    func(r *run) error { return r.change(companyPart, "store-ca", "certs/ca.pem") },
		"everything-works": pointAtBank,
		"only-online-customers": func(r *run) error {
			if err := r.approveScripts(); err != nil {
				return err
			}
			return r.change(checkoutPart, "web-shop-policy", "default-src 'self'; form-action 'self'")
		},
		"settings-refused": func(r *run) error {
			good, err := os.ReadFile(r.path("certs", "terminal-settings", "approved", "STORE001.json"))
			if err != nil {
				return err
			}
			return os.WriteFile(r.path("certs", "terminal-settings", "STORE001.json"), good, 0o644)
		},
		"someone-elses-shop": func(*run) error { return nil }, // only needs the answers
		"turned-away": func(r *run) error {
			if err := os.WriteFile(r.path("settings", "routes.csv"), []byte(routes), 0o644); err != nil {
				return err
			}
			return r.restart(switchPart)
		},
		"who-said-no":   func(r *run) error { return r.change(switchPart, "harbour-ca", "certs/ca.pem") },
		"morning-shift": func(r *run) error { return r.change(companyPart, "store-ca", "certs/ca.pem") },

		// In a lesson, this is what the learner is asked to do.
		"one-sale": func(r *run) error {
			if _, err := r.sell("approve", 20_00); err != nil {
				return err
			}
			if err := find("one-sale").refresh(r); err != nil {
				return err
			}
			if r.answers[2] != "4" {
				return fmt.Errorf("%s programs wrote about the sale, want 4", r.answers[2])
			}
			return nil
		},
		"read-a-message": func(*run) error { return nil },
		"where-the-pin-goes": func(r *run) error {
			for _, want := range []struct{ pin, code string }{{"9999", "55"}, {"9999", "55"}, {"9999", "55"}, {"1234", "75"}} {
				if o, err := r.sellWithPIN("bankpin", want.pin, 21_00); err != nil || o.Code != want.code {
					return fmt.Errorf("PIN %s got code %q, want %q (%v)", want.pin, o.Code, want.code, err)
				}
			}
			return nil
		},
		"no-answer": func(*run) error { return nil },
		"is-it-you": func(r *run) error {
			for name, c := range map[string]struct {
				sale func() (outcome, error)
				want pos.Status
			}{
				"a small tap":        {func() (outcome, error) { return r.tap("approve", 15_00) }, pos.Approved},
				"a tap that is over": {func() (outcome, error) { return r.tap("approve", 150_00) }, pos.Declined},
				"an order":           {func() (outcome, error) { return r.order(true) }, pos.Approved},
			} {
				if o, err := c.sale(); err != nil || o.Status != c.want {
					return fmt.Errorf("%s ended with %+v, %v", name, o, err)
				}
			}
			return nil
		},
		"one-or-two": func(r *run) error {
			for card, held := range map[string]bool{"bankpin": false, "approve": true} {
				o, err := r.sell(card, 20_00)
				if err != nil {
					return err
				}
				if !until(25*time.Second, func() bool {
					lines, _ := r.bankLog(o.ID)
					last := lines[len(lines)-1]
					return lines[0].Held == held && (last.Msg == "money captured") == held
				}) {
					return fmt.Errorf("the sale with the %s card wasn't held and collected as the lesson says", card)
				}
			}
			return nil
		},
		"follow-the-money":   func(*run) error { return nil },
		"what-a-thief-wants": func(*run) error { return nil },

		"after-the-tidy-up": func(r *run) error {
			return r.machines().rules(payEdge, "s/dport 8343/dport 8443/", "ip access-list extended CHECKOUT-TO-GATEWAY",
				"no permit tcp any host 10.70.1.10 eq 8343", "permit tcp any host 10.70.1.10 eq 8443")
		},
		"the-spare-line": func(r *run) error {
			return r.machines().configure(storeEdge, "router bgp 65010", "address-family ipv4",
				"neighbor 198.51.100.2 prefix-list OURS out", "do clear ip bgp * soft out")
		},
		"back-but-slow": func(r *run) error {
			err := r.machines().configure(storeEdge, "router bgp 65010", "address-family ipv4", "no neighbor 198.51.100.2 route-map PREFER in",
				"neighbor 203.0.113.2 route-map PREFER in")
			if err == nil && !until(45*time.Second, func() bool { return r.machines().route() == mainLine }) {
				err = errors.New("the router didn't go back to the main line")
			}
			return err
		},
		"opens-then-hangs": func(r *run) error {
			return r.machines().rules(storeEdge, "/chain FROM-INTERNET {/a tcp flags \\& syn == syn tcp option maxseg size set 1360",
				"interface GigabitEthernet1", "ip tcp adjust-mss 1360")
		},
		"the-guest-list": func(r *run) error {
			return r.machines().rules(storeEdge, "/port 8080/d", "ip access-list extended FROM-GUEST", "no 5", "ip access-list extended FROM-CHECKOUT", "no 5")
		},
		"the-long-way-round": func(r *run) error {
			return r.machines().configure(storeEdge, "ip prefix-list THEIRS permit 10.70.1.0/24", "router bgp 65010", "address-family ipv4",
				"neighbor 198.51.100.2 prefix-list THEIRS in", "neighbor 203.0.113.2 prefix-list THEIRS in", "do clear ip bgp * soft in")
		},
	}
}

func (r *run) change(part, key, value string) error {
	if err := r.set(part, key, value); err != nil {
		return err
	}
	return r.restart(part)
}

func (r *run) approveScripts() error {
	good, err := os.ReadFile(r.path("web-shop-approved", r.answers[1]))
	if err != nil {
		return err
	}
	return os.WriteFile(r.path("web-shop", r.answers[1]), good, 0o644)
}

func pointAtBank(r *run) error {
	return r.change(companyPart, "bank", r.parts[bankPart].loaded["addr"])
}

var bin string

// onDesk is set when the tests run on the desk of the full lab, against its
// machines. network/README.md says how. Only one drill fits there at a time.
// LAB_DESK=docker is the lab of scripts/docker.sh, with its Linux routers.
var onDesk = os.Getenv("LAB_DESK") != ""

func TestMain(m *testing.M) {
	if onDesk {
		bin = "/lab/bin"
		os.Exit(m.Run())
	}
	// TestNothingIsLeftWhenTheDrillsAreKilled kills a copy of this program. That
	// copy couldn't delete a folder of its own, and it needs none.
	if os.Getenv("START_PARTS") != "" {
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "drills")
	if err != nil {
		panic(err)
	}
	bin = filepath.Join(dir, "bin")
	out, err := exec.Command("go", "build", "-o", bin+"/", "../cmd/...").CombinedOutput()
	os.Stderr.Write(out)
	code := 1
	if err == nil {
		code = m.Run()
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

func find(id string) *drill {
	for i := range all {
		if all[i].id == id {
			return &all[i]
		}
	}
	return nil
}

// lastPort starts below the ports a system gives out by itself, so nothing
// else takes a port between the test choosing it and a part using it.
var lastPort = func() *atomic.Int32 {
	n := new(atomic.Int32)
	n.Store(20000 + rand.Int32N(10000))
	return n
}()

func freePorts(t *testing.T) (p Ports) {
	t.Helper()
	for _, port := range []*int{
		&p.Till, &p.Company, &p.Bank, &p.Stranger, &p.Settings, &p.Switch, &p.Harbour, &p.Report,
	} {
		for *port == 0 {
			try := int(lastPort.Add(1))
			if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", try)); err == nil {
				l.Close()
				*port = try
			}
		}
	}
	return p
}

func newBoard(t *testing.T) *Board {
	t.Helper()
	dir := t.TempDir()
	if err := os.Symlink(bin, filepath.Join(dir, "bin")); err != nil {
		t.Fatal(err)
	}
	packets, err := filepath.Abs("../packets")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(packets, filepath.Join(dir, "packets")); err != nil {
		t.Fatal(err)
	}
	place, ports := Here(false), Ports{
		Till: 8080, Company: 8443, Bank: 5001, Stranger: 5002, Settings: 8445,
		Switch: 5010, Harbour: 5003, Report: 8092,
	}
	if onDesk {
		place = Machines(os.Getenv("LAB_DESK") == "docker")
	} else {
		ports = freePorts(t)
	}
	b, err := New(dir, ports, place)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b
}

// Every drill must be broken at the start, need both the repair and the right
// answers, and be solved by them.
func TestEveryDrillCanBeSolved(t *testing.T) {
	if len(repairs) != len(all) {
		t.Fatalf("%d repairs for %d drills", len(repairs), len(all))
	}
	for _, d := range all {
		t.Run(d.id, func(t *testing.T) {
			if d.network && !onDesk {
				t.Skip("needs the routers")
			}
			t.Parallel()
			b := newBoard(t)
			if err := b.start(d.id); err != nil {
				t.Fatal(err)
			}
			if b.steps == 0 || b.done != b.steps {
				t.Errorf("the page's bar stops at %d of %d", b.done, b.steps)
			}
			right := b.run.answers
			if d.refresh != nil {
				if err := d.refresh(b.run); err != nil {
					t.Fatal(err)
				}
			}
			if len(right) != len(d.questions) {
				t.Fatalf("%d answers for %d questions", len(right), len(d.questions))
			}
			solves := func(answers []string) bool {
				t.Helper()
				findings, err := b.check(answers)
				if err != nil {
					t.Fatal(err)
				}
				t.Log(findings)
				return b.solved
			}
			onlyAnswers := d.lesson || scenes[d.id].OnlyAnswers
			if !onlyAnswers && solves(right) {
				t.Fatal("solved before it was repaired")
			}
			if err := repairs[d.id](b.run); err != nil {
				t.Fatal(err)
			}
			if d.counted { // must not say which answers are wrong
				findings, err := b.check(append([]string{"wrong"}, right[1:]...))
				want := fmt.Sprintf("%d of %d are right.", len(right)-1, len(right))
				if err != nil || findings[0].Detail != want || len(findings) > 1 && findings[1].Name == b.run.fill(d.questions[1].Ask) {
					t.Fatalf("got %v, %v, want only %q", findings, err, want)
				}
			}
			if len(right) > 0 && solves(nil) {
				t.Fatal("solved without its answers")
			}
			if !solves(right) {
				t.Fatal("still not solved after the repair")
			}
			page, err := json.Marshal(b.state())
			if left := regexp.MustCompile(`\{[a-z-]+\}`).Find(page); err != nil || left != nil {
				t.Errorf("the page shows %s as it is (%v)", left, err)
			}
			if _, kept := b.past[d.id]; !kept {
				t.Fatal("not on the list of solved drills")
			}
			if a := goals[d.id].Alarm; a != nil {
				testAlarm(t, b, a)
			}
		})
	}
}

// The answer to the first question of the case is what the packets show.
func TestSpareLineLosesOnlyTheAnswer(t *testing.T) {
	if !onDesk {
		t.Skip("needs the routers")
	}
	b := newBoard(t)
	if err := b.start("the-spare-line"); err != nil {
		t.Fatal(err)
	}
	r := b.run
	if arrived, err := r.machines().arrives(companyPart, "10.50.10.0/24", func() { r.place.knock(checkoutPart, "10.70.1.10:8443") }); err != nil || !arrived {
		t.Error("the shop's packet doesn't reach the payment processor", err)
	}
}

func TestExtraDoorsInTheFirewallAreFound(t *testing.T) {
	for rules, want := range map[string]string{
		// Good repairs, as the routers print them. The first is from a real CSR1000v.
		"\r\n\r\nExtended IP access list CHECKOUT-TO-GATEWAY\r\n    10 permit tcp any host 10.70.1.10 eq 8443 (76 matches)\r\n    20 permit tcp any host 10.70.1.20 eq 8445": "",
		"    10 permit tcp host 203.0.113.1 host 10.70.1.10 eq 8443 log\n    20 deny ip any any\n":                                                                           "",
		"\t\tip daddr 10.70.1.10 tcp dport 8443 counter packets 6 bytes 360 accept\n\t\tip daddr 10.70.1.20 tcp dport 8445 accept\n":                                         "",
		"\t\ttcp dport 8443 ip saddr 203.0.113.1 ip daddr 10.70.1.10 accept\n\t\ttcp dport 9443 drop\n":                                                                      "",
		"\t\tct direction reply ct state established accept\n\t\tct state related accept\n\t\tiifname \"eth2\" oifname \"eth3\" jump GATEWAY-TO-BANK\n":                      "",
		"    10 permit tcp any host 10.70.1.10 eq 8443 log-input (4 matches)\r\n":                                                                                            "",
		"table ip lab {\n\tchain FORWARD {\n\t\ttype filter hook forward priority filter; policy drop;\n\t\tct state related accept\n\t}\n" +
			"\tchain ROUTES {\n\t\ttcp dport 179 counter packets 9 bytes 540 accept\n\t}\n}\n": "",
		// Too much.
		"    30 permit udp any host 10.70.1.10 eq 8443\r\n":                                 "30 permit udp any host 10.70.1.10 eq 8443",
		"\tchain MORE {\n\t\ttcp dport 9443 accept\n\t}\n":                                  "tcp dport 9443 accept",
		"\tchain FORWARD {\n\t\ttype filter hook forward priority filter; policy accept;\n": "type filter hook forward priority filter; policy accept;",
		"    10 permit tcp any host 10.70.1.10 eq 8443 9443\n":                              "10 permit tcp any host 10.70.1.10 eq 8443 9443",
		"    30 permit tcp any host 10.70.1.10 eq 9443 (3 matches)\n":                       "30 permit tcp any host 10.70.1.10 eq 9443 (3 matches)",
		"    30 permit tcp any host 10.70.1.10\n":                                           "30 permit tcp any host 10.70.1.10",
		"    30 permit ip any any\n":                                                        "30 permit ip any any",
		"\t\tip daddr 10.70.1.10 tcp dport { 8443, 9443 } counter accept\n":                 "ip daddr 10.70.1.10 tcp dport { 8443, 9443 } counter accept",
		"\t\tip daddr 10.70.1.10 accept\n":                                                  "ip daddr 10.70.1.10 accept",
		"\t\ttcp dport 8443 accept\n":                                                       "tcp dport 8443 accept",
		"\t\tct state new accept\n":                                                         "ct state new accept",
	} {
		if got := extraDoor(rules); got != want {
			t.Errorf("%q: got %q", rules, got)
		}
	}
}

// Without this message the sender keeps sending packets that are too big, and
// never hears why they don't arrive.
func TestThePaymentProcessorsRouterSaysThatAPacketIsTooBig(t *testing.T) {
	b := newBoard(t)
	if m, ok := b.lab.place.(*machines); !ok || !m.docker {
		t.Skip("needs the Linux router")
	}
	if err := b.start("the-guest-list"); err != nil { // leaves this router alone
		t.Fatal(err)
	}
	m := b.run.machines()
	if _, err := m.on("root@"+payEdge, "ip link set eth2 mtu 1400"); err != nil {
		t.Fatal(err)
	}
	defer m.on("root@"+payEdge, "ip link set eth2 mtu 1500")
	// A sender remembers the smaller size for ten minutes, but not over a new route.
	if _, err := m.on(internet, "ip route replace 10.70.1.10/32 via 198.51.100.6 dev eth1"); err != nil {
		t.Fatal(err)
	}
	defer m.on(internet, "ip route del 10.70.1.10/32")
	heard, _ := m.on(internet, "timeout 8 tcpdump -i any -c 1 -nn 'icmp[0] == 3 and icmp[1] == 4' 2>/dev/null & sleep 1; "+
		"head -c 6000 /dev/zero | timeout 4 nc -w 3 10.70.1.10 8443 >/dev/null 2>&1; wait")
	if !strings.Contains(heard, "need to frag (mtu 1400)") {
		t.Errorf("the sender heard %q", heard)
	}
}

func TestALeftoverRuleIsOneThatLetsPacketsThrough(t *testing.T) {
	for rules, want := range map[string]bool{
		"    5 permit tcp host 10.50.10.10 eq 8080 any established (12 matches)\n":                                    true,
		"    5 deny tcp host 10.50.10.10 eq 8080 any\n":                                                               false,
		"    10 permit tcp host 10.50.10.10 host 10.70.1.10 eq 8443 (8080 matches)\n":                                 false,
		"\t\tip saddr 10.50.10.10 tcp sport 8080 tcp flags & (rst | ack) != 0x0 counter packets 3 bytes 180 accept\n": true,
		"\t\tip saddr 10.50.10.10 tcp sport 8080 counter packets 3 bytes 180 drop\n":                                  false,
	} {
		if got := allowsPage(rules); got != want {
			t.Errorf("%q: got %v", rules, got)
		}
	}
}

// The desk shows the card terminal to a browser outside Docker. The guest's laptop can
// reach the desk, and mustn't find the card terminal there.
func TestGuestCannotGoThroughTheDesk(t *testing.T) {
	if !onDesk {
		t.Skip("needs the guest's laptop")
	}
	b := newBoard(t)
	if err := b.start("someone-elses-shop"); err != nil { // has the card terminal and the switch report
		t.Fatal(err)
	}
	// The card terminal, the switch report, the page itself, and the desk's screen.
	for _, door := range []string{"10.99.0.1:8080", "10.99.0.1:8092", "10.99.0.1:8090", "10.99.0.1:3389"} {
		if answer := b.run.place.knock(guestWifi, door); answer != refused {
			t.Errorf("%s is %s", door, answer)
		}
	}
}

// Letting in more than the case needs, or leaving half of the fault behind,
// mustn't count.
func TestNetworkShortcutsAreNotRepairs(t *testing.T) {
	if !onDesk {
		t.Skip("needs the routers")
	}
	for name, shortcut := range map[string]func(*machines) error{
		"after-the-tidy-up": func(m *machines) error {
			return m.rules(payEdge, "s/dport 8343/dport 8400-8500/", "ip access-list extended CHECKOUT-TO-GATEWAY",
				"no permit tcp any host 10.70.1.10 eq 8343", "permit tcp any host 10.70.1.10 range 8400 8500")
		},
		"after-the-tidy-up, one far away": func(m *machines) error {
			return m.rules(payEdge, "s/dport 8343/dport { 8443, 9443 }/", "ip access-list extended CHECKOUT-TO-GATEWAY",
				"no permit tcp any host 10.70.1.10 eq 8343", "permit tcp any host 10.70.1.10 eq 8443", "permit tcp any host 10.70.1.10 eq 9443")
		},
		"the-guest-list": func(m *machines) error {
			return m.rules(storeEdge, "/ip daddr 10.50.10.10 tcp dport 8080/d", "ip access-list extended FROM-GUEST", "no 5")
		},
		"the-spare-line": func(m *machines) error {
			err := m.configure(storeEdge, "no ip prefix-list BACKUP", "ip prefix-list BACKUP seq 5 permit 10.50.0.0/16 le 24",
				"router bgp 65010", "address-family ipv4", "network 10.50.30.0 mask 255.255.255.0", "do clear ip bgp * soft out")
			// A Cisco router takes up to a minute to announce a new network.
			if err == nil && !until(75*time.Second, func() bool {
				out, _ := m.on(providerB, "vtysh -c 'show bgp ipv4 unicast neighbors 198.51.100.1 routes'")
				return strings.Contains(out, "10.50.30.0/24")
			}) {
				err = errors.New("provider B never heard about the guests' network")
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBoard(t)
			id, _, _ := strings.Cut(name, ",")
			if err := b.start(id); err != nil {
				t.Fatal(err)
			}
			if err := shortcut(b.run.machines()); err != nil {
				t.Fatal(err)
			}
			if !until(20*time.Second, b.run.online) {
				t.Fatal("the card terminal didn't come back")
			}
			if findings, err := b.check(b.run.answers); err != nil || b.solved || findings[len(findings)-1].OK {
				t.Error("it counted", findings, err)
			}
		})
	}
}

// The other good repair lets the card terminal learn the smaller size. It must have
// forgotten that when the case starts again.
func TestNarrowLineCanBePlayedAgain(t *testing.T) {
	if !onDesk {
		t.Skip("needs the routers")
	}
	b := newBoard(t)
	for range 2 {
		if err := b.start("opens-then-hangs"); err != nil {
			t.Fatal(err)
		}
		if err := b.run.machines().rules(storeEdge, "/chain FROM-INTERNET {/a icmp code frag-needed accept",
			"ip access-list extended FROM-INTERNET", "5 permit icmp any any packet-too-big"); err != nil {
			t.Fatal(err)
		}
		if findings, err := b.check(b.run.answers); err != nil || !b.solved {
			t.Fatal(findings, err)
		}
	}
}

// testAlarm checks that the example would have caught the fault.
func testAlarm(t *testing.T, b *Board, a *alarm) {
	t.Helper()
	if b.lab.noPackets != "" {
		t.Skip("packets aren't being recorded here: " + b.lab.noPackets)
	}
	r := httptest.NewRequest("POST", "/", nil)
	for _, filter := range []string{"card", `card.code == "00"`} { // cries wolf
		if s, err := b.tryAlarm(r, filter); err != nil || s.FalseAlarms == 0 || s.FirstFalse == 0 || s.perfect() {
			t.Errorf("%s: %+v, %v", filter, s, err)
		}
	}
	if s, err := b.tryAlarm(r, "no such filter"); err == nil {
		t.Errorf("accepted a broken filter: %+v", s)
	}
	if b.drill.id == "strange-sales" { // misses the card that was real
		if s, err := b.tryAlarm(r, `card.code == "14"`); err != nil || s.Caught == 0 || s.Caught == s.Events {
			t.Errorf("an alarm on code 14: %+v, %v", s, err)
		}
	}
	if b.drill.id == "morning-shift" { // sees the stranger's own name, but not ours used by a stranger
		if s, err := b.tryAlarm(r, `card.terminal != "STORE001"`); err != nil || s.Caught != s.Events-1 || s.FalseAlarms != 0 {
			t.Errorf("an alarm on other terminals: %+v, %v", s, err)
		}
	}
	if b.past[b.drill.id].Alarm != "" {
		t.Error("kept an alarm that wasn't right")
	}
	s, err := b.tryAlarm(r, b.run.fill(a.Example))
	if err != nil || !s.perfect() || b.past[b.drill.id].Alarm == "" {
		t.Errorf("the example %s: %+v, %v", b.run.fill(a.Example), s, err)
	}
	t.Log(s)
}

// Every drill needs something to take away, and only names what is on the
// official lists.
func TestGoals(t *testing.T) {
	if len(goals) != len(all) {
		t.Errorf("%d goals for %d drills", len(goals), len(all))
	}
	for _, d := range all {
		g := goals[d.id]
		if g.Can == "" || d.learned.Cause == "" || d.learned.Tell == "" || len(d.hints) == 0 {
			t.Errorf("%s isn't finished", d.id)
		}
		if d.lesson != (g.Urgent == "") || !d.lesson && (!validCall(g.Urgent) || g.Why == "" || roles[g.Role].Name == "") {
			t.Errorf("%s: urgency %q, role %q", d.id, g.Urgent, g.Role)
		}
		for _, id := range g.Attacks {
			if attacks[id].Name == "" {
				t.Errorf("%s: unknown technique %s", d.id, id)
			}
		}
		for _, number := range g.Rules {
			if rules[number] == "" {
				t.Errorf("%s: unknown rule %s", d.id, number)
			}
		}
		for _, q := range d.questions {
			if len(q.Choices) == 1 {
				t.Errorf("%s: %q has one choice", d.id, q.Ask)
			}
		}
	}
}

// A surprise keeps its name, and what the learner wrote ends up in the case file.
func TestMysteryAndCaseFile(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	for _, d := range all { // leaves one drill to be picked, and every lesson
		if d.id != "where-is-my-money" && !d.lesson {
			b.past[d.id] = record{Solved: time.Now()}
		}
	}
	if err := b.start(""); err != nil {
		t.Fatal(err)
	}
	state := func() string {
		text, err := json.Marshal(b.state())
		if err != nil {
			t.Fatal(err)
		}
		_, now, _ := strings.Cut(string(text), `"now":`)
		return now
	}
	if s := state(); !strings.Contains(s, `"id":"mystery"`) || strings.Contains(s, "where-is-my-money") {
		t.Errorf("the name shows: %s", s)
	}
	if err := b.keep(func(*record, string) {}); err == nil {
		t.Error("kept notes on a drill that isn't solved")
	}
	if b.call("Never") == nil || b.call(callWeek) != nil || b.call(callNow) != nil || b.urgency != callWeek {
		t.Errorf("urgency is %q, want the first valid call", b.urgency)
	}
	disk := b.progress
	b.progress = filepath.Join(b.root, "missing", "progress.json")
	if _, err := b.check(b.run.answers); err == nil || b.solved {
		t.Error("counted as solved, although it couldn't be saved")
	}
	b.progress = disk
	if _, err := b.check(b.run.answers); err != nil || !b.solved {
		t.Fatal("not solved", err)
	}
	if s := state(); !strings.Contains(s, "where-is-my-money") {
		t.Errorf("still a mystery after it was solved: %s", s)
	}
	note := func(path, text string) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1"+path, strings.NewReader(url.Values{"text": {text}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Host = "127.0.0.1:8090"
		w := httptest.NewRecorder()
		b.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatal(path, w.Code, w.Body)
		}
	}
	note("/api/update", "Your money is back.\nSorry.")
	first := b.run.fill(b.drill.complaint)
	b.run.amount += 100 // as if it was played again, with a new amount
	note("/api/change", "Why: a test")
	second := b.run.fill(b.drill.complaint)
	if first == second {
		t.Fatal("this complaint should name the amount")
	}
	b.past["one-sale"] = record{Solved: time.Now(), Update: "It is a question."}
	w := httptest.NewRecorder()
	b.caseFile(w, nil)
	for _, want := range []string{"**In my own words:**\n\n> It is a question.", "**Complaint:** " + first, "**The complaint that this is about:** " + second + "\n\n**My change record:**\n\n> Why: a test",
		"**The update I wrote:**\n\n> Your money is back.\n> Sorry.", "I called it:** This week. The lab's own answer: Today", "PCI DSS 10.2.1"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("the case file lacks %q", want)
		}
	}
}

// The help desk's shortcut makes the card terminal take any settings, but must not count.
func TestSwitchingOffTheCheckIsNotARepair(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("settings-refused"); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(b.run.confFile(checkoutPart))
	if err != nil {
		t.Fatal(err)
	}
	off := strings.Replace(string(conf), "settings-key =", "# settings-key =", 1)
	if err := os.WriteFile(b.run.confFile(checkoutPart), []byte(off), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.restart(checkoutPart); err != nil {
		t.Fatal(err)
	}
	if said, err := b.run.newSettings(); err != nil || !said.OK {
		t.Fatalf("the shortcut should work: %v, %v", said, err)
	}
	if _, err := b.check(b.run.answers); err != nil || b.solved {
		t.Fatalf("solved by switching off the check (%v)", err)
	}
}

// The code and the missing rule are two holes. Closing one mustn't count.
func TestHalfARepairOfTheWebShopDoesNotCount(t *testing.T) {
	for name, half := range map[string]func(*run) error{
		"only the rule":   func(r *run) error { return r.change(checkoutPart, "web-shop-policy", "default-src 'self'") },
		"only the script": (*run).approveScripts,
		"a wide rule": func(r *run) error {
			return errors.Join(r.approveScripts(), r.change(checkoutPart, "web-shop-policy", "default-src 'self'; img-src *"))
		},
		"no payment": func(r *run) error {
			page := r.path("web-shop", "index.html")
			text, err := os.ReadFile(page)
			if err != nil {
				return err
			}
			for _, s := range shopScripts {
				text = bytes.ReplaceAll(text, []byte(`<script src="`+s.file+`" defer></script>`), nil)
			}
			return errors.Join(os.WriteFile(page, text, 0o644), r.change(checkoutPart, "web-shop-policy", "default-src 'self'"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBoard(t)
			if err := b.start("only-online-customers"); err != nil {
				t.Fatal(err)
			}
			if err := half(b.run); err != nil {
				t.Fatal(err)
			}
			findings, err := b.check(b.run.answers)
			if err != nil || b.solved || findings[len(findings)-1].Detail == "" {
				t.Fatal("it counted", findings, err)
			}
			t.Log(findings[len(findings)-1].Detail)
		})
	}
}

// The list of approved scripts names every script on the page, and nothing in the
// changed files gives the thief's address to a search.
func TestTheWebShopsEvidence(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("only-online-customers"); err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(b.run.path("web-shop-approved", "list.txt"))
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := b.run.shopFile("")
	if err != nil {
		t.Fatal(err)
	}
	var changed []string
	for _, tag := range scriptTag.FindAll(page, -1) {
		file := string(scriptFile.FindSubmatch(tag)[1])
		text, _, err := b.run.shopFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(list), "\n"+file+"\n") {
			t.Errorf("%s isn't on the list", file)
		}
		if !strings.Contains(string(list), fmt.Sprintf("%x", sha256.Sum256(text))) {
			changed = append(changed, file)
		}
		if strings.Contains(string(text), "example") {
			t.Errorf("%s has the address in one piece", file)
		}
	}
	if len(changed) != 1 || changed[0] != b.run.answers[1] {
		t.Errorf("%v changed, want %s", changed, b.run.answers[1])
	}
}

// Harbour Bank's own settings are not the learner's to change.
func TestSwitchingOffHarboursEncryptionIsNotARepair(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("who-said-no"); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(b.run.confFile(harbourPart))
	if err != nil {
		t.Fatal(err)
	}
	off := strings.NewReplacer("\ncert =", "\n# cert =", "\nkey =", "\n# key =").Replace(string(conf))
	if err := os.WriteFile(b.run.confFile(harbourPart), []byte(off), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.restart(harbourPart); err != nil {
		t.Fatal(err)
	}
	findings, err := b.check(b.run.answers)
	if err != nil || b.solved {
		t.Fatalf("solved by switching off Harbour's encryption (%v)", err)
	}
	for _, f := range findings[:len(findings)-1] {
		if !f.OK {
			t.Errorf("the shortcut should work: %+v", f)
		}
	}
}

// The page must not hold the answer to a drill that isn't solved, and other
// websites must not be able to use it.
func TestPageKeepsSecrets(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	page := httptest.NewServer(b.Handler())
	defer page.Close()
	ask := func(method, path, origin, host string) (int, string) {
		t.Helper()
		r, err := http.NewRequest(method, page.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if host != "" {
			r.Host = host
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, _ := ask("POST", "/api/start?id=strange-sales", "https://example.com", ""); code != http.StatusForbidden {
		t.Errorf("another website could start a drill: %d", code)
	}
	if code, _ := ask("GET", "/api/state", "", "example.com:80"); code != http.StatusForbidden {
		t.Errorf("the page answers to another name: %d", code)
	}
	if code, body := ask("POST", "/api/start?id=strange-sales", "", ""); code != http.StatusOK {
		t.Fatal(code, body)
	}
	_, state := ask("GET", "/api/state", "", "")
	g := goals["strange-sales"]
	secrets := []string{b.run.answers[0], b.drill.learned.Cause, b.drill.learned.Tell, b.drill.hints[0], g.Can, g.Why, g.Alarm.Why, "Card Testing"}
	for _, secret := range secrets {
		if strings.Contains(state, secret) {
			t.Errorf("the page gives away %q", secret)
		}
	}
	ask("POST", "/api/hint", "", "")
	if _, state = ask("GET", "/api/state", "", ""); !strings.Contains(state, `"hints_left":4`) {
		t.Error("the hint wasn't shown")
	}
	if err := b.restart(harbourPart); err == nil {
		t.Error("restarted a part this drill doesn't have")
	}
}

// Each of these makes the complaint go away and leaves the cause, or gives the
// bank's rules away.
func TestShortcutsAtTheBankAreNotRepairs(t *testing.T) {
	for name, c := range map[string]struct {
		id       string
		shortcut func(*run) error
	}{
		"the bank lets anybody in": {"nobody-signed-on", func(r *run) error { return r.change(bankPart, "sign-on", "") }},
		"the bank takes the old number": {"nobody-signed-on", func(r *run) error {
			return r.change(bankPart, "sign-on", oldMember)
		}},
		"the bank waits longer":     {"only-when-quiet", func(r *run) error { return r.change(bankPart, "hang-up-after", "10m") }},
		"only restarted":            {"never-paid", func(r *run) error { return r.restart(companyPart) }},
		"everything in one message": {"never-paid", func(r *run) error { return r.change(companyPart, "credit-cards", "one-message") }},
		"the bank takes any tap":    {"only-small-taps", func(r *run) error { return r.change(bankPart, "tap-limit", "250.00") }},
		"nobody can tap":            {"only-small-taps", func(r *run) error { return r.change(checkoutPart, "tap-limit", "0") }},
		"still too much for a tap":  {"only-small-taps", func(r *run) error { return r.change(checkoutPart, "tap-limit", "200.00") }},
		"the bank takes any order":  {"yes-on-the-phone", func(r *run) error { return r.change(bankPart, "online-limit", "500.00") }},
		"no customer is asked": {"yes-on-the-phone", func(r *run) error {
			return errors.Join(r.change(companyPart, "customer-proof", "pass-on"), r.change(checkoutPart, "web-shop-confirm", "false"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBoard(t)
			if err := b.start(c.id); err != nil {
				t.Fatal(err)
			}
			if err := c.shortcut(b.run); err != nil {
				t.Fatal(err)
			}
			findings, err := b.check(b.run.answers)
			if err != nil || b.solved || findings[len(findings)-1].Detail == "" {
				t.Fatal("it counted", findings, err)
			}
			t.Log(findings[len(findings)-1].Detail)
		})
	}
}
