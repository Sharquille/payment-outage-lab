package drills

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The two routers. In EVE-NG they are Cisco's. In Docker they are Linux, where
// FRR takes the same commands for the routes and nftables holds the rules.
const (
	storeEdge = "store-edge"
	payEdge   = "pay-edge"
)

var routers = []string{storeEdge, payEdge}

// labMachines are the others that have to answer before the lab can start.
var labMachines = append(slices.Clone(partMachines), providerA, providerB, guestWifi)

// goodConfig is each Cisco router's own copy of how it should be.
const goodConfig = "bootflash:payment-lab.cfg"

// restoreLinux does the same on a Linux router, see network/router.inc.
const restoreLinux = "for port in eth0 eth1 eth2 eth3 eth4; do ip link set $port up; done; cp /etc/good/nftables.conf /etc/nftables.conf && nft -f /etc/nftables.conf && " +
	"/usr/lib/frr/frr-reload.py --reload /etc/good/frr.conf"

// ready waits for every machine, and takes a step for each one that is there.
// The routers take a few minutes to start.
func (m *machines) ready(ctx context.Context, step func()) error {
	answers := func(machine, command string) error {
		for {
			_, err := m.on(machine, command)
			if err == nil {
				return nil
			}
			select {
			case <-ctx.Done():
				return err
			case <-time.After(3 * time.Second):
			}
		}
	}
	arrived := func(err error) error {
		if err == nil {
			step()
		}
		return err
	}
	if err := everywhere(labMachines, func(machine string) error {
		return arrived(answers(machine, "true"))
	}); err != nil {
		return err
	}
	return everywhere(routers, func(router string) error {
		if m.docker {
			return arrived(answers(router, "show bfd peers"))
		}
		if err := answers(router, "show clock"); err != nil {
			return err
		}
		files, err := m.on(router, "dir bootflash: | include payment-lab.cfg")
		if err == nil && !strings.Contains(files, "payment-lab.cfg") {
			err = m.configure(router, "file prompt quiet", "do copy running-config "+goodConfig)
		}
		return arrived(err)
	})
}

// configure types settings on a router, one line at a time.
func (m *machines) configure(router string, lines ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := ssh(ctx, router, "")
	cmd.Args = append(slices.Clone(cmd.Args[:len(cmd.Args)-2]), "-T", router) // no command, so it opens a session
	cmd.Stdin = strings.NewReader("terminal length 0\nconfigure terminal\n" + strings.Join(lines, "\n") + "\nend\nexit\n")
	out, err := cmd.CombinedOutput()
	typed := ""
	for line := range strings.Lines(string(out)) {
		if strings.HasPrefix(line, "% ") {
			return fmt.Errorf("%s didn't take %q: %s", router, typed, line)
		}
		if strings.HasPrefix(line, router) {
			typed = strings.TrimSpace(line)
		}
	}
	if err != nil && !strings.Contains(string(out), router+"#exit") {
		return fmt.Errorf("%s: %w: %s", router, err, out)
	}
	return nil
}

// rules changes a router's firewall: with a sed command on a Linux router, and
// with typed lines on a Cisco one.
func (m *machines) rules(router, sed string, cisco ...string) error {
	if !m.docker {
		return m.configure(router, cisco...)
	}
	_, err := m.on("root@"+router, "sed -i "+shellWord(sed)+" /etc/nftables.conf && nft -f /etc/nftables.conf")
	return err
}

// resetNetwork puts back whatever the last drill or its learner changed.
func (m *machines) resetNetwork(l *lab) error {
	reset := map[string]string{
		providerA: "ip link set eth0 up; ip link set eth1 up; ip route del " + narrowRoute + " 2>/dev/null; true",
		providerB: "ip link set eth0 up; ip link set eth1 up; tc qdisc del dev eth1 root 2>/dev/null; ip route del " + falseRoute + " 2>/dev/null; ip route del " + shopRoute + " via 198.51.100.1 proto boot 2>/dev/null; ip route del " + bankRoute + " 2>/dev/null; " +
			"vtysh -c 'configure terminal' -c 'router bgp 65102' -c 'address-family ipv4 unicast' " +
			"-c 'no network " + falseRoute + "' -c 'no neighbor 198.51.100.6 prefix-list HIDE out' >/dev/null 2>&1; " +
			"vtysh -c 'configure terminal' -c 'no ip prefix-list HIDE' >/dev/null 2>&1; true",
	}
	err := everywhere(append([]string{providerA, providerB}, routers...), func(machine string) error {
		if command, ok := reset[machine]; ok {
			_, err := m.on(machine, command)
			return err
		}
		if m.docker {
			_, err := m.on("root@"+machine, restoreLinux)
			return err
		}
		changes, err := m.on(machine, "show archive config differences "+goodConfig+" system:running-config")
		if err == nil && !strings.Contains(changes, "No changes were found") {
			if _, err = m.on(machine, "configure replace "+goodConfig+" force"); err == nil && machine == storeEdge {
				err = m.choose()
			}
		}
		return err
	})
	if err != nil {
		return err
	}
	if !until(60*time.Second, func() bool {
		// The payment processor is reached, and its program hasn't started.
		answer := m.knock(checkoutPart, l.at("company"))
		return m.route() == mainLine && m.backupReady() && (answer == refused || answer == opened)
	}) {
		return errors.New("the network didn't come up. Are the routers and both providers running?")
	}
	if m.docker {
		return nil // loading the rules again set their counters to 0
	}
	return everywhere(routers, func(router string) error { // what happened before is no evidence for this drill
		return m.configure(router, "do clear logging", "", "do clear ip access-list counters")
	})
}

// choose makes the shop's router pick its routes again at once. By itself it only
// acts on a new preference after half a minute. "clear ip bgp *" is no shortcut:
// it also makes the router forget the shop's own network for up to a minute.
func (m *machines) choose() error {
	return m.configure(storeEdge, "do clear ip bgp "+mainLine, "do clear ip bgp "+backupLine)
}

// route is the address that the shop's router sends payments to.
func (m *machines) route() string {
	out, _ := m.on(storeEdge, "show ip route 10.70.1.10 | include from|via")
	for _, next := range []string{mainLine, backupLine} {
		if strings.Contains(out, next) {
			return next
		}
	}
	return ""
}

// arrives reports whether a packet from a network reaches a machine during try.
func (m *machines) arrives(machine, network string, try func()) (bool, error) {
	recorded := make(chan string, 1)
	go func() {
		out, _ := m.on(machine, "timeout 5 tcpdump -i eth0 -c 1 -nn src net "+network+" 2>&1")
		recorded <- out
	}()
	for len(recorded) == 0 { // the recording may start late, so keep trying until it ends
		time.Sleep(time.Second)
		try()
	}
	out := <-recorded
	if !strings.Contains(out, "listening on") {
		return false, fmt.Errorf("%s couldn't record its packets: %s", machine, out)
	}
	return strings.Contains(out, " > "), nil
}

// backupReady reports whether the shop's router could use the backup line.
func (m *machines) backupReady() bool {
	out, err := m.on(storeEdge, "show ip bgp 10.70.1.0/24 | include "+backupLine)
	return err == nil && strings.Contains(out, backupLine)
}

// The providers' addresses on the shop's two lines.
const (
	mainLine   = "203.0.113.2"
	backupLine = "198.51.100.2"
)
