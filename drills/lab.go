// Package drills breaks the lab on purpose, so people can practise finding out
// why. It runs the bank, the payment processor and the checkout, on this computer
// or on machines of their own, records their packets, and checks whether the
// learner really fixed the fault.
package drills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"payment-outage-lab/pos"
)

// Ports is where each part listens. Stranger is only used to break things.
type Ports struct {
	Till, Company, Bank, Stranger int
	Settings                      int
	Switch, Harbour, Report       int
}

func (p Ports) services() map[string]int {
	return map[string]int{
		"till": p.Till, "company": p.Company, "bank": p.Bank, "settings": p.Settings,
		"switch": p.Switch, "harbour": p.Harbour, "report": p.Report, "stranger": p.Stranger,
	}
}

// cards are the ports worth recording. The other two only carry web pages.
func (p Ports) cards() []int {
	return []int{p.Company, p.Bank, p.Stranger, p.Settings, p.Switch, p.Harbour}
}

const (
	bankPart     = "bank"
	companyPart  = "payment-processor"
	checkoutPart = "checkout"
	settingsPart = "settings-server"
	switchPart   = "switch"
	harbourPart  = "harbour-bank"
)

// The parts a drill runs, in the order they start.
var (
	threeParts   = []string{bankPart, companyPart, checkoutPart}
	withSettings = []string{bankPart, companyPart, settingsPart, checkoutPart}
	withSwitch   = []string{bankPart, harbourPart, switchPart, companyPart, checkoutPart}
)

// programs says how to run each part. In conf, {bank} and its like stand for
// ports, and a line that starts with # is off.
var programs = map[string]struct {
	title, binary string
	args          []string
	conf          string
}{
	bankPart: {title: "Bank", binary: "bank", conf: `# The bank's settings. Restart the bank after a change.
addr = {bank-at}
settings = certs/bank.json

# These two encrypt the line to the bank. Both ends must agree.
# cert = certs/bank.pem
# key = certs/bank-key.pem
`},
	harbourPart: {title: "Harbour Bank", binary: "bank", conf: `# Harbour Bank's settings. In a real job you couldn't see or change these.
addr = {harbour-at}
settings = certs/harbour-bank.json
# cert = certs/bank.pem
# key = certs/bank-key.pem
`},
	companyPart: {title: "Payment processor", binary: "gateway", conf: `# The payment processor's settings. Restart the payment processor after a change.
addr = {company-at}
bank = {bank-at}
cert = certs/gateway.pem
key = certs/gateway-key.pem
keys = certs/gateway.json

# Remembers which sale IDs were used, also after a restart.
used = data/used-sales.json

# Encrypts the line to the bank, and checks the bank's certificate.
# bank-ca = certs/ca.pem

# Only lets in checkouts that have their own certificate.
# store-ca = certs/ca.pem
`},
	checkoutPart: {title: "Checkout", binary: "pos", args: []string{"till", "-tls-keys=tls-keys.txt"}, conf: `# The checkout's settings. Restart the checkout after a change.
listen = {till-at}
gateway = https://{company-at}
certs = certs
data = data

# The most the store will risk while there is no line to the bank, in dollars.
offline-sale-limit = 50.00
offline-total-limit = 200.00
`},
	settingsPart: {title: "Settings server", binary: "settings-server", conf: `# The payment processor's settings server. Restart it after a change.
addr = {settings-at}
cert = certs/settings.pem
key = certs/settings-key.pem
folder = certs/terminal-settings
`},
	switchPart: {title: "Switch", binary: "switch", conf: `# The switch's settings. Restart the switch after a change.
addr = {switch-at}
report = {report-at}
our-acquirer = 400001
keys = certs/switch.json
routes = settings/routes.csv
our-bank = {bank-at}
harbour-bank = {harbour-at}

# Encrypts the line to Harbour Bank, and checks its certificate.
# harbour-ca = certs/ca.pem
`},
}

// part is one running program.
type part struct {
	cmd    *exec.Cmd
	done   chan struct{} // closed when the program has stopped
	loaded map[string]string
}

func (p *part) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// lab is the programs and the packet recorder, working from one folder.
type lab struct {
	dir, bin      string
	ports         Ports
	place         place
	names         []string // of the parts in this drill
	parts         map[string]*part
	stopRecording func()
	noPackets     string      // why nothing is being recorded
	cutShort      atomic.Bool // the recording has ended before the drill
}

func (l *lab) path(name ...string) string { return filepath.Join(append([]string{l.dir}, name...)...) }

func (l *lab) confFile(name string) string { return l.path("settings", name+".conf") }

// empty makes the lab's folder, or empties the one that is there. That one stays
// the same folder, so a terminal that is open in it keeps working.
func (l *lab) empty() error {
	if info, err := os.Lstat(l.dir); err != nil || !info.IsDir() { // a link can lead anywhere, so it goes
		if err := os.RemoveAll(l.dir); err != nil {
			return err
		}
		return os.Mkdir(l.dir, 0o755)
	}
	files, err := os.ReadDir(l.dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := os.RemoveAll(l.path(file.Name())); err != nil {
			return err
		}
	}
	return nil
}

// prepare empties the lab's folder and writes new keys and settings.
func (l *lab) prepare(names []string) error {
	if err := l.empty(); err != nil {
		return err
	}
	l.names, l.parts = names, map[string]*part{}
	for _, dir := range []string{"settings", "logs"} {
		if err := os.MkdirAll(l.path(dir), 0o755); err != nil {
			return err
		}
	}
	if out, err := exec.Command(filepath.Join(l.bin, "labcert"), "-dir", l.path("certs"), "-drills").CombinedOutput(); err != nil {
		return fmt.Errorf("making certificates: %w: %s", err, out)
	}
	for _, name := range names {
		if err := os.WriteFile(l.confFile(name), []byte(l.fill(programs[name].conf)), 0o644); err != nil {
			return err
		}
	}
	return l.place.prepare(l)
}

// at is the address of a service, as the parts' settings write it.
func (l *lab) at(service string) string {
	return fmt.Sprintf("%s:%d", l.place.host(service), l.ports.services()[service])
}

// fill replaces {bank} with the bank's port, {bank-host} with its address, and
// {bank-at} with both.
func (l *lab) fill(text string) string {
	var pairs []string
	for name, port := range l.ports.services() {
		pairs = append(pairs, "{"+name+"}", strconv.Itoa(port), "{"+name+"-host}", l.place.host(name), "{"+name+"-at}", l.at(name))
	}
	for name, word := range l.place.words() {
		pairs = append(pairs, "{"+name+"}", word)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// add puts more lines at the end of a part's settings.
func (l *lab) add(name, conf string) error {
	f, err := os.OpenFile(l.confFile(name), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(l.fill(conf))
	return errors.Join(err, f.Close())
}

// set changes one setting in a file. Without a value, it is switched off.
func (l *lab) set(name, key, value string) error {
	text, err := os.ReadFile(l.confFile(name))
	if err != nil {
		return err
	}
	lines := strings.Split(string(text), "\n")
	for i, line := range lines {
		if k, _, ok := strings.Cut(strings.TrimPrefix(line, "# "), " = "); ok && k == key {
			if value == "" {
				lines[i] = "# " + strings.TrimPrefix(line, "# ")
			} else {
				lines[i] = key + " = " + value
			}
			return os.WriteFile(l.confFile(name), []byte(strings.Join(lines, "\n")), 0o644)
		}
	}
	return fmt.Errorf("%s has no setting %q", name, key)
}

func readConf(file string) (map[string]string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	conf := map[string]string{}
	for i, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d of %s should look like: name = value", i+1, filepath.Base(file))
		}
		conf[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return conf, nil
}

// start runs a part with the settings in its file.
func (l *lab) start(name string) error {
	conf, err := readConf(l.confFile(name))
	if err != nil {
		return err
	}
	program := programs[name]
	args := slices.Clone(program.args)
	for key, value := range conf {
		args = append(args, "-"+key+"="+value)
	}
	if err := l.place.send(l); err != nil {
		return err
	}
	log, err := openLog(l.path("logs", name+".log"))
	if err != nil {
		return err
	}
	p := &part{cmd: l.place.command(l, name, args), done: make(chan struct{}), loaded: conf}
	p.cmd.Stdout, p.cmd.Stderr = log, log
	if err := p.cmd.Start(); err != nil {
		return errors.Join(err, log.file.Close())
	}
	l.parts[name] = p
	go func() { p.cmd.Wait(); log.file.Close(); close(p.done) }()
	select {
	case <-p.done:
		return fmt.Errorf("the %s stopped straight away. The reason is at the end of logs/%s.log", strings.ToLower(program.title), name)
	case <-time.After(400 * time.Millisecond):
		return nil
	}
}

func (l *lab) stop(name string) {
	p := l.parts[name]
	if p == nil || !p.running() {
		return
	}
	l.place.signal(name, p, syscall.SIGTERM)
	l.place.signal(name, p, syscall.SIGCONT) // a frozen program only stops once it is woken
	if runtime.GOOS == "darwin" {
		l.place.signal(name, p, syscall.SIGTERM) // a Mac can lose the first one if the program was frozen
	}
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		l.place.signal(name, p, syscall.SIGKILL)
		p.cmd.Process.Kill()
		<-p.done
	}
}

func (l *lab) restart(name string) error {
	l.stop(name)
	return l.start(name)
}

func (l *lab) freeze(name string) error { return l.place.signal(name, l.parts[name], syscall.SIGSTOP) }

// loseNextReply makes the bank handle one sale without answering it.
func (l *lab) loseNextReply() error {
	defer time.Sleep(100 * time.Millisecond) // the bank needs a moment to notice
	return l.place.signal(bankPart, l.parts[bankPart], syscall.SIGUSR1)
}

func (l *lab) stopAll() {
	everywhere(l.names, func(name string) error { l.stop(name); return nil })
	if l.stopRecording != nil {
		l.stopRecording()
		l.stopRecording = nil
	}
}

// record saves the packets between the parts, from before they start.
func (l *lab) record() {
	l.noPackets, l.stopRecording = "", nil
	l.cutShort.Store(false)
	var stopping atomic.Bool
	stop, err := l.place.record(l, func() {
		if !stopping.Load() {
			l.cutShort.Store(true)
		}
	})
	if err != nil {
		l.noPackets = err.Error()
		return
	}
	l.stopRecording = func() { stopping.Store(true); stop() }
}

// notRecording says why packets aren't being saved, or nothing if they are.
func (l *lab) notRecording() string {
	if l.noPackets == "" && l.cutShort.Load() {
		return "a recorder has stopped, because its file is full or its machine is off. You can still open what it saved. For a new recording, start again from the list."
	}
	return l.noPackets
}

// recording returns the packets so far. With keys, the checkout's HTTPS is
// unlocked for whoever opens the file. A machine's name asks for what that
// machine saw; without one, each connection is in the recording once.
func (l *lab) recording(ctx context.Context, machine string, keys bool) (file string, err error) {
	if machine != "" && !slices.Contains(l.place.views(l), machine) { // it becomes part of a file's name
		return "", errors.New("nothing is recorded there")
	}
	if l.noPackets != "" {
		return "", errors.New("packets aren't being recorded: " + l.noPackets)
	}
	packets, err := l.place.packets(ctx, l, machine)
	if err != nil || !keys {
		return packets, err
	}
	if err := l.place.fetch(l, checkoutPart, "tls-keys.txt"); err != nil {
		return "", err
	}
	if info, err := os.Stat(l.path("tls-keys.txt")); err != nil || info.Size() == 0 {
		return "", errors.New("there are no keys yet, because the checkout hasn't finished an encrypted connection")
	}
	file = l.path("packets-unlocked.pcapng")
	os.Remove(file) // somebody may still be downloading the last one
	if out, err := exec.CommandContext(ctx, wiresharkTool("editcap"), "--inject-secrets", "tls,"+l.path("tls-keys.txt"), packets, file).CombinedOutput(); err != nil {
		return "", fmt.Errorf("unlocking needs editcap, which comes with Wireshark: %w: %s", err, out)
	}
	return file, nil
}

func (l *lab) till(path string) string {
	return fmt.Sprintf("http://%s:%d%s", l.place.web("till"), l.ports.Till, path)
}

type outcome struct {
	ID string `json:"id"`
	pos.Result
}

// sell makes one sale at the card terminal, the way a cashier would.
func (l *lab) sell(card string, cents int64) (o outcome, err error) {
	return l.sellWithPIN(card, "1234", cents)
}

func (l *lab) sellWithPIN(card, pin string, cents int64) (o outcome, err error) {
	return l.post("/api/sales", map[string]any{"card": card, "pin": pin, "cents": cents})
}

// tap makes one sale without a PIN.
func (l *lab) tap(card string, cents int64) (o outcome, err error) {
	return l.post("/api/sales", map[string]any{"card": card, "cents": cents, "tap": true})
}

// order pays for the order in the web shop. The customer may have said yes in the
// bank's app.
func (l *lab) order(confirmed bool) (o outcome, err error) {
	return l.post("/shop/pay", map[string]any{"number": "4111 1111 1111 1111", "expires": "12/29", "code": "123", "confirmed": confirmed})
}

func (l *lab) post(path string, order map[string]any) (o outcome, err error) {
	body, err := json.Marshal(order)
	if err != nil {
		return o, err
	}
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(l.till(path), "application/json", bytes.NewReader(body))
	if err != nil {
		return o, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return o, fmt.Errorf("the card terminal answered %s", resp.Status)
	}
	return o, json.NewDecoder(resp.Body).Decode(&o)
}

// ask reads one of the card terminal's lists.
func (l *lab) ask(path string, into any) error {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(l.till(path))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(into)
}

func (l *lab) online() bool {
	var status struct{ Online bool }
	return l.ask("/api/status", &status) == nil && status.Online
}

// until waits for something to become true.
func until(limit time.Duration, ready func() bool) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ready() {
			return true
		}
	}
	return ready()
}

// bankLog returns what the banks wrote down about one sale.
func (l *lab) bankLog(sale string) (lines []bankLine, err error) {
	for _, name := range l.names {
		if programs[name].binary != "bank" {
			continue
		}
		text, err := os.ReadFile(l.path("logs", name+".log"))
		if err != nil {
			return nil, err
		}
		for _, line := range bytes.Split(text, []byte("\n")) {
			var b bankLine
			if json.Unmarshal(line, &b) == nil && b.Sale == sale {
				lines = append(lines, b)
			}
		}
	}
	return lines, nil
}

type bankLine struct {
	Msg, Sale, Code string
	Refunded        int64
	Held            bool `json:"only_held"`
}

// free reports whether nothing else is using the lab's ports.
func (l *lab) free() error {
	for service, port := range l.ports.services() {
		listener, err := net.Listen("tcp", l.at(service))
		if err != nil {
			return fmt.Errorf("port %d is already in use. Is scripts/card-terminal.sh, or another copy of the drills, still running?", port)
		}
		listener.Close()
	}
	return nil
}
