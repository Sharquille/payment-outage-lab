package drills

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Machines other than the parts. An outsider's sales come from the internet.
const (
	internet  = providerB
	providerA = "provider-a"
	providerB = "provider-b"
	guestWifi = "guest-wifi"
)

// machines runs each part on its own machine, and works on them with ssh, the
// way a support desk does. A machine has the same name as its part, and
// network/desk.sh says where to find it.
type machines struct {
	docker bool // the lab of scripts/docker.sh: Linux routers, and a browser outside
	mu     sync.Mutex
	ways   map[string]int // ports on this machine that lead through another one
}

// Machines is a place for New: the machines of the full lab, in EVE-NG or in
// Docker.
func Machines(inDocker bool) place { return &machines{docker: inDocker, ways: map[string]int{}} }

func (*machines) host(service string) string {
	return map[string]string{
		"till":    "0.0.0.0", // its own network, and the desk's
		"company": "10.70.1.10", "settings": "10.70.1.20", "old-settings": "10.70.1.20",
		"stranger": "127.0.0.1", // hides on the payment company's own machine
		"bank":     "10.70.2.10", "switch": "10.70.2.20", "harbour": "10.70.2.30",
		"report": "10.99.0.15",
	}[service]
}

func (m *machines) web(service string) string {
	if m.docker { // the desk passes these on, see relayPages
		return "127.0.0.1"
	}
	return webMachine(service)
}

// Outside returns this machine's addresses, without the one that the rest of the
// lab in Docker knows. A guest on the Wi-Fi can reach that one.
func Outside() ([]string, error) {
	name, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	docker, err := net.LookupHost(name)
	return append(docker, "127.0.0.1"), err
}

// relayPages lets a browser outside Docker reach the card terminal and the switch report,
// which have no way out of the lab themselves.
func (m *machines) relayPages(p Ports) error {
	addresses, err := Outside()
	if err != nil {
		return err
	}
	for service, port := range map[string]int{"till": p.Till, "report": p.Report} {
		for _, address := range addresses {
			if _, err := startRelay(net.JoinHostPort(address, strconv.Itoa(port)), fmt.Sprintf("%s:%d", webMachine(service), port)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *machines) routerKind() string {
	if m.docker {
		return "linux"
	}
	return "cisco"
}

func (m *machines) terminal(l *lab) (where, enter string) {
	if m.docker {
		return "docker", intoDocker(l, "payment-lab-desk")
	}
	return "desk", ""
}

func webMachine(service string) string {
	if service == "report" {
		return switchPart
	}
	return checkoutPart
}

func (*machines) words() map[string]string {
	return map[string]string{
		"on-payment-company": "ssh payment-company ",
		"bank-state":         "ssh bank ps -o pid,stat,args",
		"listeners":          "ssh payment-company netstat -ltnp",
	}
}

// opens says which connections each machine starts, so that a recording made at
// both ends holds them once.
func (m *machines) opens(l *lab) map[string]string {
	p := l.ports
	return map[string]string{
		checkoutPart: tcpPorts(p.Company, p.Settings, p.OldSettings),
		companyPart:  tcpPorts(p.Bank, p.Stranger, p.Harbour, p.Switch),
		switchPart:   tcpPorts(p.Bank, p.Harbour),
		harbourPart:  tcpPorts(p.Switch),
		internet:     fmt.Sprintf("tcp port %d and host 198.51.100.5", p.Company),
	}
}

func ssh(ctx context.Context, machine, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", machine, command)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// on runs a command on a machine and returns what it says.
func (*machines) on(machine, command string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := ssh(ctx, machine, command).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s: %w: %s", machine, err, bytes.TrimSpace(out))
	}
	return string(out), nil
}

// everywhere does one job for several machines at once.
func everywhere(machines []string, job func(machine string) error) error {
	problems := make([]error, len(machines))
	var wait sync.WaitGroup
	for i, machine := range machines {
		wait.Go(func() { problems[i] = job(machine) })
	}
	wait.Wait()
	return errors.Join(problems...)
}

var partMachines = []string{checkoutPart, companyPart, settingsPart, bankPart, switchPart, harbourPart}

func (m *machines) prepare(l *lab) error {
	if err := os.MkdirAll(l.path("packets"), 0o755); err != nil {
		return err
	}
	clean := func(machine string) error {
		_, err := m.on(machine, "for f in /run/lab/*.pid; do [ ! -f $f ] || { kill -9 $(cat $f); rm $f; }; done 2>/dev/null; "+
			"killall -q tcpdump; "+stopSpy+"; rm -rf /lab/certs /lab/settings /lab/data /lab/web-shop /lab/tls-keys.txt; mkdir -p /run/lab; chown lab /lab")
		return err
	}
	if err := everywhere(partMachines, clean); err != nil {
		return err
	}
	return m.resetNetwork(l)
}

// send gives each part's machine the files its settings name, and nothing else.
func (m *machines) send(l *lab) error {
	return everywhere(l.names, func(name string) error {
		files, err := l.needs(name)
		if err != nil {
			return err
		}
		archive, err := exec.Command("tar", append([]string{"-C", l.dir, "-cf", "-"}, files...)...).Output()
		if err != nil {
			return fmt.Errorf("packing files for %s: %w", name, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		unpack := ssh(ctx, name, "tar -C /lab -xf - && chown -R lab /lab")
		unpack.Stdin = bytes.NewReader(archive)
		if out, err := unpack.CombinedOutput(); err != nil {
			return fmt.Errorf("sending files to %s: %w: %s", name, err, out)
		}
		return nil
	})
}

// needs returns the files that a part's settings name.
func (l *lab) needs(name string) ([]string, error) {
	conf, err := readConf(l.confFile(name))
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, value := range conf {
		value = filepath.Clean(value) // "certs/" is the whole folder too, with everyone's keys
		if !filepath.IsLocal(value) || value == "." || value == "certs" || value == "data" {
			continue
		}
		if _, err := os.Stat(l.path(value)); err == nil {
			files[value] = true
		}
	}
	if name == checkoutPart {
		for _, pattern := range []string{"ca.pem", "cards.json", "STORE001*", "settings-signer.json"} {
			found, _ := filepath.Glob(l.path("certs", pattern))
			for _, file := range found {
				files[filepath.Join("certs", filepath.Base(file))] = true
			}
		}
	}
	return slices.Collect(maps.Keys(files)), nil
}

// shellWord makes a word safe for a machine's shell. Learners write the settings.
func shellWord(word string) string { return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'" }

func pidFile(name string) string { return "/run/lab/" + name + ".pid" }

func (*machines) command(_ *lab, name string, args []string) *exec.Cmd {
	command := "cd /lab && echo $$ >" + pidFile(name) + " && exec su-exec lab /app"
	for _, arg := range args {
		command += " " + shellWord(arg)
	}
	return ssh(context.Background(), name, command)
}

func (m *machines) signal(name string, _ *part, s syscall.Signal) error {
	names := map[syscall.Signal]string{
		syscall.SIGTERM: "TERM", syscall.SIGKILL: "KILL", syscall.SIGCONT: "CONT", syscall.SIGSTOP: "STOP", syscall.SIGUSR1: "USR1",
	}
	_, err := m.on(name, fmt.Sprintf("kill -%s $(cat %s)", names[s], pidFile(name)))
	return err
}

func (m *machines) from(machine, address string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	port := m.ways[machine+" "+address]
	if port == 0 {
		free, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		port = free.Addr().(*net.TCPAddr).Port
		free.Close()
	}
	// Asking again for a way that is still open changes nothing.
	if _, err := m.on(machine, "true"); err != nil {
		return "", err
	}
	way := fmt.Sprintf("127.0.0.1:%d", port)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "ssh", "-O", "forward", "-L", way+":"+address, machine).CombinedOutput(); err != nil {
		return "", fmt.Errorf("reaching %s through %s: %w: %s", address, machine, err, out)
	}
	m.ways[machine+" "+address] = port
	return way, nil
}

func (m *machines) knock(machine, address string) knocked {
	host, port, _ := net.SplitHostPort(address)
	out, err := m.on(machine, "nc -zv -w 2 "+shellWord(host)+" "+shellWord(port))
	switch {
	case err == nil:
		return opened
	case strings.Contains(out, "refused"):
		return refused
	case strings.Contains(out, "timed out"), strings.Contains(out, "unreachable"): // a Cisco firewall says so
		return silent
	}
	return untried
}

// stopSpy ends the relay that spy starts. The brackets keep pkill from finding
// the shell that runs it.
const stopSpy = "pkill -f '[b]usybox nc'"

// spy needs no program of its own: like many thieves, it uses what is there.
func (m *machines) spy(l *lab) (*relay, error) {
	start := fmt.Sprintf("echo $$ >%s && exec busybox nc -lk -s %s -p %d -e /bin/busybox nc %s %d",
		pidFile("nc"), l.place.host("stranger"), l.ports.Stranger, l.place.host("bank"), l.ports.Bank)
	cmd := ssh(context.Background(), companyPart, start)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	lines := func(state string) int {
		out, _ := m.on(companyPart, "netstat -tan")
		n := 0
		for line := range strings.Lines(out) {
			if f := strings.Fields(line); len(f) == 6 && f[3] == l.at("stranger") && f[5] == state {
				n++
			}
		}
		return n
	}
	stop := func() {
		m.on(companyPart, stopSpy)
		cmd.Process.Kill()
		cmd.Wait()
	}
	if !until(5*time.Second, func() bool { return lines("LISTEN") > 0 }) {
		stop()
		return nil, errors.New("the stranger didn't start")
	}
	return &relay{open: func() int { return lines("ESTABLISHED") }, stop: stop}, nil
}

// record saves what every machine sees. A provider passes packets on, so it sees
// each one twice: coming in and going out.
func (m *machines) record(l *lab, ended func()) (stop func(), err error) {
	watched := m.views(l)
	left := newRoom()
	var mu sync.Mutex
	var stops []func()
	stop = func() {
		everywhere(watched, func(machine string) error { m.on(machine, "killall -q tcpdump"); return nil })
		for _, stop := range stops {
			stop()
		}
	}
	err = everywhere(watched, func(machine string) error {
		command := "exec tcpdump"
		for _, arg := range recorderArgs("any", tcpPorts(l.ports.cards()...)+" or icmp") {
			command += " " + shellWord(arg)
		}
		stopOne, err := tcpdump(l.path("packets", machine+".pcap"), ssh(context.Background(), machine, command), left, ended)
		if err != nil {
			return fmt.Errorf("%s: %w", machine, err)
		}
		mu.Lock()
		defer mu.Unlock()
		stops = append(stops, stopOne)
		return nil
	})
	if err != nil {
		stop()
		return nil, err
	}
	return stop, nil
}

func (m *machines) packets(ctx context.Context, l *lab, machine string) (string, error) {
	if machine != "" {
		return l.path("packets", machine+".pcap"), nil
	}
	merged := l.path("packets.pcap")
	os.Remove(merged) // somebody may still be downloading the last one
	args := []string{"-F", "pcap", "-w", merged}
	for name, filter := range m.opens(l) {
		file := l.path("packets", name+".pcap")
		if _, err := os.Stat(file); err != nil {
			continue
		}
		part := l.path("packets", name+".part")
		// tcpdump complains about the packet that is still being written.
		exec.CommandContext(ctx, "tcpdump", "-r", file, "-w", part, filter).Run()
		defer os.Remove(part)
		args = append(args, part)
	}
	if out, err := exec.CommandContext(ctx, wiresharkTool("mergecap"), args...).CombinedOutput(); err != nil {
		return "", fmt.Errorf("joining the recordings: %w: %s", err, out)
	}
	return merged, nil
}

// views are the machines a learner can look at the packets from.
func (*machines) views(l *lab) []string {
	return append(slices.Clone(l.names), providerA, providerB)
}

func (*machines) fetch(l *lab, name, file string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := ssh(ctx, name, "cat /lab/"+shellWord(file)).Output()
	if err != nil {
		return nil // it hasn't been written yet
	}
	return os.WriteFile(l.path(file), out, 0o600)
}
