package drills

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// place is where the parts run: all on this computer, or each on a machine of
// its own, as in EVE-NG. The lab's folder stays with the drills either way.
type place interface {
	// host is the address a service listens on, as the other parts write it.
	host(service string) string
	// web is where a browser finds a service.
	web(service string) string
	// words are commands that differ between places, for use in hints.
	words() map[string]string

	// prepare removes what the last drill left behind.
	prepare(*lab) error
	// send gives every part the files it needs.
	send(*lab) error
	command(l *lab, name string, args []string) *exec.Cmd
	signal(name string, p *part, s syscall.Signal) error
	// from returns an address that leads to another one, starting at a machine.
	from(machine, address string) (string, error)
	// knock tries to open a connection from a machine.
	knock(machine, address string) knocked
	// spy listens on the stranger's port and passes everything on to the bank.
	spy(*lab) (*relay, error)

	// record starts saving packets, and returns how to stop.
	record(*lab) (stop func(), err error)
	// views are the machines whose own recording a learner can ask for.
	views(*lab) []string
	// packets returns the recording made at one machine, or at all of them.
	packets(ctx context.Context, l *lab, machine string) (string, error)
	// fetch copies a file that a part wrote into the lab's folder.
	fetch(l *lab, name, file string) error
}

// knocked is what came back from a try to connect.
type knocked string

const (
	opened  knocked = "opened"
	refused knocked = "refused" // the machine was reached, but nothing listens there
	silent  knocked = "silent"  // something on the way threw it away
	untried knocked = "untried" // the test itself didn't work, so it proves nothing
)

// here runs every part on this computer.
type here struct {
	open bool // in a container, where the browser is outside
}

// Here is a place for New: this computer. In a container the web pages must
// answer on every address, because Docker brings the browser in from outside.
func Here(inContainer bool) place { return here{inContainer} }

func (h here) host(service string) string {
	if h.open && (service == "till" || service == "report") {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}

func (here) web(string) string { return "127.0.0.1" }

func (here) words() map[string]string {
	return map[string]string{
		"on-payment-company": "",
		"bank-state":         "ps -ax -o pid,stat,command | grep bin/bank",
		"listeners":          "lsof -nP -iTCP -sTCP:LISTEN",
	}
}

func (here) prepare(*lab) error { return nil }
func (here) send(*lab) error    { return nil }

func (here) command(l *lab, name string, args []string) *exec.Cmd {
	cmd := exec.Command(filepath.Join(l.bin, programs[name].binary), args...)
	cmd.Dir = l.dir
	return cmd
}

func (here) signal(_ string, p *part, s syscall.Signal) error { return p.cmd.Process.Signal(s) }

func (here) from(_, address string) (string, error) { return address, nil }

func (here) knock(_, address string) knocked {
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	switch {
	case err == nil:
		conn.Close()
		return opened
	case errors.Is(err, syscall.ECONNREFUSED):
		return refused
	}
	return silent
}

func (here) spy(l *lab) (*relay, error) { return startRelay(l.at("stranger"), l.at("bank")) }

func (here) fetch(*lab, string, string) error { return nil }

func (here) record(l *lab) (stop func(), err error) {
	loopback := "lo"
	if runtime.GOOS == "darwin" {
		loopback = "lo0"
	}
	return tcpdump(l.path("packets.pcap"), exec.Command("tcpdump", recorderArgs(loopback, tcpPorts(l.ports.cards()...))...))
}

func (here) views(*lab) []string { return nil }

func (here) packets(_ context.Context, l *lab, _ string) (string, error) {
	return l.path("packets.pcap"), nil
}

func recorderArgs(port, filter string) []string {
	return []string{"-i", port, "-U", "--immediate-mode", "-c", "500000", "-w", "-", filter}
}

func tcpPorts(ports ...int) string {
	var filter []string
	for _, port := range ports {
		filter = append(filter, fmt.Sprintf("tcp port %d", port))
	}
	return strings.Join(filter, " or ")
}

// tcpdump starts a recorder and returns once it is listening, so a recording
// holds the start of every connection.
func tcpdump(file string, cmd *exec.Cmd) (stop func(), err error) {
	out, err := os.Create(file)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &said
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	stop = func() {
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
	}
	// It writes the file's header first.
	if until(5*time.Second, func() bool { info, err := os.Stat(file); return err == nil && info.Size() > 0 }) {
		return stop, nil
	}
	cmd.Process.Kill()
	cmd.Wait()
	return nil, errors.New(strings.TrimSpace(said.String()))
}
