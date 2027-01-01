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
	"sync"
	"sync/atomic"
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
	// terminal says where the learner finds one: on the desk's screen, on this
	// computer (here), or in Docker, with the command that leads into it.
	terminal(l *lab) (where, enter string)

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

	// record starts saving packets, and returns how to stop. It calls ended if a
	// recorder stops by itself.
	record(l *lab, ended func()) (stop func(), err error)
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
		"on-payment-processor": "",
		"bank-state":           "ps -ax -o pid,stat,command | grep bin/bank",
		"listeners":            "lsof -nP -iTCP -sTCP:LISTEN",
	}
}

func (h here) terminal(l *lab) (where, enter string) {
	switch {
	case !h.open:
		return "here", ""
	case os.Getenv("DISPLAY") != "":
		return "desk", ""
	}
	return "docker", intoDocker(l, "payment-lab")
}

// intoDocker is the command for a terminal in the lab's folder. The names are
// the ones that docs/small-lab.md and scripts/docker.sh give the desk.
func intoDocker(l *lab, name string) string {
	return "docker exec -it -u desk -w " + l.dir + " " + name + " sh -l"
}

func (here) prepare(*lab) error { return nil }
func (here) send(*lab) error    { return nil }

func (here) command(l *lab, name string, args []string) *exec.Cmd {
	cmd := exec.Command(filepath.Join(l.bin, programs[name].binary), args...)
	cmd.Dir, cmd.SysProcAttr = l.dir, together()
	return cmd
}

// together puts a program in one group with the others on this computer, so that
// none is left behind if the drills are killed or crash.
func together() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pgid: guard()}
}

// guard starts the first member of that group. It waits for a line that never
// comes. When the drills are gone, the waiting ends, and it kills the whole
// group, also a frozen program.
var guard = sync.OnceValue(func() int {
	cmd := exec.Command("sh", "-c", "read -r _; kill -9 0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if _, err := cmd.StdinPipe(); err != nil {
		return 0
	}
	if err := cmd.Start(); err != nil {
		return 0 // then every program gets a group of its own
	}
	guardian = cmd
	return cmd.Process.Pid
})

// guardian keeps this end of the pipe open for as long as the drills run.
var guardian *exec.Cmd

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

func (here) record(l *lab, ended func()) (stop func(), err error) {
	loopback := "lo"
	if runtime.GOOS == "darwin" {
		loopback = "lo0"
	}
	cmd := exec.Command("tcpdump", recorderArgs(loopback, tcpPorts(l.ports.cards()...))...)
	cmd.SysProcAttr = together()
	return tcpdump(l.path("packets.pcap"), cmd, newRoom(), ended)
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
// holds the start of every connection. It calls ended when the recorder stops,
// which it also does when nothing is left of the room it shares with the others.
func tcpdump(file string, cmd *exec.Cmd, left *atomic.Int64, ended func()) (stop func(), err error) {
	out, err := os.Create(file)
	if err != nil {
		return nil, err
	}
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = recording{out, left}, &said
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, out.Close())
	}
	done := make(chan struct{})
	go func() {
		cmd.Wait() // at once, or it would stay in the list of programs as a dead one
		out.Close()
		close(done)
		ended()
	}()
	stop = func() {
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}
	// It writes the file's header first.
	started := func() bool { info, err := os.Stat(file); return err == nil && info.Size() > 0 }
	until(5*time.Second, func() bool {
		select {
		case <-done:
			return true
		default:
			return started()
		}
	})
	if started() {
		return stop, nil
	}
	stop()
	return nil, errors.New(strings.TrimSpace(said.String()))
}
