package drills

// A lab may stay on for weeks. These tests are about what it leaves behind:
// programs, connections, files and a page that waits.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestARecorderThatEndsIsNoticed(t *testing.T) {
	for name, c := range map[string]struct {
		script string
		early  bool // it ends by itself
	}{
		"full":     {"echo header", true},
		"stubborn": {"trap '' TERM; echo header; while :; do sleep 0.1; done", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ended := make(chan bool, 1)
			cmd := exec.Command("sh", "-c", c.script)
			stop, err := tcpdump(filepath.Join(t.TempDir(), "packets.pcap"), cmd, newRoom(), func() { ended <- true })
			if err != nil {
				t.Fatal(err)
			}
			if !c.early {
				stop()
			}
			select {
			case <-ended:
			case <-time.After(time.Second):
				t.Fatal("nobody noticed that it ended")
			}
			if cmd.ProcessState == nil {
				t.Error("it stays behind as a dead program")
			}
			stop()
		})
	}
}

func TestARecorderThatCannotStartSaysWhyAtOnce(t *testing.T) {
	began := time.Now()
	_, err := tcpdump(filepath.Join(t.TempDir(), "packets.pcap"), exec.Command("sh", "-c", "echo no permission >&2; exit 1"), newRoom(), func() {})
	if err == nil || err.Error() != "no permission" {
		t.Errorf("the reason is %v", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("it took %v", took)
	}
}

// The page mustn't promise packets that nobody saves any more.
func TestThePageSaysThatTheRecordingHasEnded(t *testing.T) {
	recorder := &fakeRecorder{}
	l := &lab{place: recorder}
	l.record()
	if why := l.notRecording(); why != "" {
		t.Errorf("a new recording says %q", why)
	}
	recorder.ended()
	if l.notRecording() == "" {
		t.Error("nothing says that the recording has ended")
	}
	l.record()
	l.stopRecording()
	recorder.ended()
	if why := l.notRecording(); why != "" {
		t.Errorf("a recording that was stopped on purpose says %q", why)
	}
}

type fakeRecorder struct {
	here
	ended func()
}

func (f *fakeRecorder) record(_ *lab, ended func()) (func(), error) {
	f.ended = ended
	return func() {}, nil
}

// Every part and the recorder must be gone when the drills are killed, also one
// that is frozen. Otherwise they keep their ports, and the next start fails.
func TestNothingIsLeftWhenTheDrillsAreKilled(t *testing.T) {
	if os.Getenv("START_PARTS") != "" { // this is the drills program of the test below
		for range 2 {
			cmd := exec.Command("sleep", "60")
			cmd.SysProcAttr = together()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			fmt.Println("part", cmd.Process.Pid)
		}
		time.Sleep(time.Minute)
	}
	for name, freeze := range map[string]bool{"running": false, "frozen": true} {
		t.Run(name, func(t *testing.T) {
			drills := exec.Command(os.Args[0], "-test.run=^TestNothingIsLeftWhenTheDrillsAreKilled$")
			drills.Env = append(os.Environ(), "START_PARTS=yes")
			out, err := drills.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := drills.Start(); err != nil {
				t.Fatal(err)
			}
			var parts []int
			for lines := bufio.NewScanner(out); len(parts) < 2 && lines.Scan(); {
				if pid, ok := strings.CutPrefix(lines.Text(), "part "); ok {
					n, err := strconv.Atoi(pid)
					if err != nil {
						t.Fatal(err)
					}
					parts = append(parts, n)
				}
			}
			if len(parts) != 2 {
				t.Fatal("the parts didn't start")
			}
			if freeze {
				syscall.Kill(parts[0], syscall.SIGSTOP)
			}
			drills.Process.Kill()
			drills.Wait()
			for _, pid := range parts {
				if !until(5*time.Second, func() bool { return syscall.Kill(pid, 0) != nil }) {
					t.Error("a part is still there")
					syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		})
	}
}

func TestAFrozenPartStopsAtOnce(t *testing.T) {
	b := newBoard(t)
	if err := b.start("one-sale"); err != nil {
		t.Fatal(err)
	}
	if err := b.lab.freeze(bankPart); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // the signal needs a moment
	begin := time.Now()
	if b.lab.stop(bankPart); time.Since(begin) > time.Second {
		t.Errorf("stopping took %v", time.Since(begin))
	}
}

func TestAThiefLeftAloneSlowsDown(t *testing.T) {
	if onDesk {
		t.Skip("needs no machines")
	}
	hour := robberHour
	robberHour = 5 * time.Second
	b := newBoard(t)
	if err := b.start("strange-sales"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close(); robberHour = hour })
	r := b.run.robber
	if !until(40*time.Second, func() bool {
		tried := r.tried.Load()
		time.Sleep(2 * time.Second)
		return r.tried.Load() == tried
	}) {
		t.Fatal("it never slowed down")
	}
	if err := repairs["strange-sales"](b.run); err != nil {
		t.Fatal(err)
	}
	if f := find("strange-sales").fixed(b.run); !f.OK {
		t.Errorf("the check doesn't see the repair of a drill that was left open: %s", f.Detail)
	}
}

// A payment company that hangs accepts the connection and says nothing. Each try
// must give its connection back.
func TestVisitorsLeaveNoConnectionsBehind(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	closed := make(chan bool, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		io.Copy(io.Discard, conn) // until the visitor leaves
		conn.Close()
		closed <- true
	}()
	who := newVisitor(&run{lab: &lab{dir: t.TempDir()}}, internet)
	who.client.Timeout = 100 * time.Millisecond
	if _, err := who.client.Get("https://" + l.Addr().String()); err == nil {
		t.Fatal("a silent payment company answered")
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the connection is still open")
	}
}

// Each part's machine gets its own keys and nobody else's, however a learner
// writes the settings.
func TestAMachineOnlyGetsItsOwnFiles(t *testing.T) {
	l := &lab{dir: t.TempDir()}
	for _, file := range []string{
		"certs/ca.pem", "certs/cards.json", "certs/STORE001.pem", "certs/settings-signer.json", "certs/bank-key.pem", "certs/gateway.json",
		"certs/terminal-settings/STORE001.json", "logs/bank.log", "settings/routes.csv", "packets.pcap", "web-shop/pay.js", "web-shop-approved/pay.js",
	} {
		if err := os.MkdirAll(filepath.Dir(l.path(file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(l.path(file), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checkout := []string{"certs/STORE001.pem", "certs/ca.pem", "certs/cards.json", "certs/settings-signer.json"}
	for _, c := range []struct {
		name, conf string
		want       []string
	}{
		{checkoutPart, "certs = certs\ndata = data", checkout},
		{checkoutPart, "certs = certs/\ndata = ./data", checkout},
		{checkoutPart, "certs = settings/../certs\ndata = .", checkout},
		{checkoutPart, "certs = ../" + filepath.Base(l.dir) + "/certs\ndata = ..", checkout},
		{bankPart, "key = certs/bank-key.pem\naddr = 127.0.0.1:1", []string{"certs/bank-key.pem"}},
		{settingsPart, "folder = certs/terminal-settings", []string{"certs/terminal-settings"}},
		{checkoutPart, "web-shop = web-shop\nweb-shop-policy = default-src 'self'; form-action 'self'", slices.Concat(checkout, []string{"web-shop"})},
	} {
		if err := os.WriteFile(l.confFile(c.name), []byte(c.conf), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := l.needs(c.name)
		if slices.Sort(got); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s with %q gets %v, %v", c.name, c.conf, got, err)
		}
	}
}

func TestDownloads(t *testing.T) {
	if onDesk {
		t.Skip("needs no machines")
	}
	b := newBoard(t)
	if err := b.start("one-sale"); err != nil {
		t.Fatal(err)
	}
	if b.lab.noPackets != "" {
		t.Skip("packets aren't being recorded here: " + b.lab.noPackets)
	}
	page := httptest.NewServer(b.Handler())
	defer page.Close()

	// The name of a machine becomes part of the file's name.
	resp, err := page.Client().Get(page.URL + "/packets?at=" + "../../elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("a recording from ../../elsewhere: %s", resp.Status)
	}

	// A browser can pause a download. The lab mustn't wait for it.
	big, err := os.OpenFile(b.lab.path("packets.pcap"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := big.Write(make([]byte, 30<<20)); err != nil {
		t.Fatal(err)
	}
	big.Close()
	resp, err = page.Client().Get(page.URL + "/packets")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.Status)
	}
	if err := b.restart(bankPart); err != nil {
		t.Errorf("during a download: %v", err)
	}
	if n, err := io.Copy(io.Discard, resp.Body); err != nil || n < 30<<20 {
		t.Errorf("the download brought %d bytes, %v", n, err)
	}
}

// Run with -race. Saving a text and starting a drill happen in two windows.
func TestSavingWhileAnotherDrillStarts(t *testing.T) {
	if onDesk {
		t.Skip("needs no machines")
	}
	b := newBoard(t)
	b.drill, b.run, b.solved = find("one-sale"), &run{lab: b.lab}, true
	var wait sync.WaitGroup
	wait.Go(func() {
		for range 20 {
			if err := b.keep(func(done *record, _ string) { done.Update = "text" }); err != nil {
				t.Error(err)
			}
		}
	})
	wait.Go(func() {
		for range 200 {
			b.start("no-such-drill")
		}
	})
	wait.Wait()
}

// A drill can stay open for weeks. How it began and what happened last must both
// still be there.
func TestAFullLogKeepsItsStartAndItsEnd(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bank.log")
	var last string
	for range 2 { // the second time is a restart of the same part
		log, err := openLog(file)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 60_000 {
			last = fmt.Sprintf(`{"msg":"sale answered","number":%d,"text":"%s"}`, i, strings.Repeat("x", 100))
			fmt.Fprintln(log, last)
			if log.size > maxLog {
				t.Fatalf("the log grew to %d bytes", log.size)
			}
		}
		log.file.Close()
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(text) > maxLog || !strings.Contains(lines[0], `"number":0,`) || lines[len(lines)-1] != last {
		t.Errorf("%d bytes, from %.60s to %.60s", len(text), lines[0], lines[len(lines)-1])
	}
	if !strings.Contains(string(text), leftOut) {
		t.Error("nothing says that lines were left out")
	}
	for _, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("half a line: %.80s", line)
		}
	}

	// A learner may empty a log to see only what is new.
	log, err := openLog(file)
	if err != nil {
		t.Fatal(err)
	}
	defer log.file.Close()
	if err := os.Truncate(file, 0); err != nil {
		t.Fatal(err)
	}
	log.size = maxLog
	fmt.Fprintln(log, "new")
	if text, err := os.ReadFile(file); string(text) != "new\n" {
		t.Errorf("after it was emptied, the log holds %d bytes, %v", len(text), err)
	}
}

func TestRecordersStopWhenTheirRoomIsUsed(t *testing.T) {
	left := newRoom()
	left.Store(1 << 20)
	dir := t.TempDir()
	var size int64
	for _, name := range []string{"bank", "switch"} { // they share the room
		ended := make(chan bool, 1)
		file := filepath.Join(dir, name+".pcap")
		stop, err := tcpdump(file, exec.Command("sh", "-c", "echo header; sleep 0.3; exec cat /dev/zero"), left, func() { ended <- true })
		if err != nil {
			if name == "bank" {
				t.Fatal(err)
			}
			continue // no room even for its first line
		}
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("it is still recording")
		}
		stop()
		if info, err := os.Stat(file); err != nil {
			t.Error(err)
		} else {
			size += info.Size()
		}
	}
	if size == 0 || size > 1<<20 {
		t.Errorf("together they wrote %d bytes", size)
	}
}

// Someone closes the laptop in the middle of a drill, or goes home.
func TestAnUnusedDrillStops(t *testing.T) {
	if onDesk {
		t.Skip("needs no machines")
	}
	limit := idleLimit
	b := newBoard(t)
	defer func() { b.Close(); idleLimit = limit }()
	page := httptest.NewServer(b.Handler())
	defer page.Close()
	ask := func(method, path string) (int, string) {
		req, err := http.NewRequest(method, page.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := page.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text)
	}
	resting := func() bool {
		_, state := ask("GET", "/api/state")
		return strings.Contains(state, `"resting":true`)
	}
	running := func() (n int) {
		for _, p := range b.lab.parts {
			if p.running() {
				n++
			}
		}
		return n
	}
	if err := b.start(""); err != nil {
		t.Fatal(err)
	}
	id := b.drill.id
	idleLimit = 2 * time.Second
	for range 6 { // somebody is using it
		if code, text := ask("POST", "/api/hint"); code != http.StatusOK {
			t.Fatal(text)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if resting() || running() == 0 {
		t.Fatal("it stopped while somebody was using it")
	}
	// From here on only an open page asks how things are.
	if !until(10*time.Second, resting) {
		t.Fatal("it never stopped")
	}
	if n := running(); n != 0 {
		t.Errorf("%d programs are still running", n)
	}
	for _, path := range []string{"/api/check", "/api/restart?part=" + b.lab.names[0]} {
		if code, text := ask("POST", path); code != http.StatusConflict || !strings.Contains(text, "Start it again") {
			t.Errorf("%s: %d %s", path, code, text)
		}
	}
	if _, err := os.Stat(b.lab.path("logs", b.lab.names[0]+".log")); err != nil {
		t.Error("the logs are gone:", err)
	}
	if b.lab.noPackets == "" {
		if code, text := ask("GET", "/packets"); code != http.StatusOK || len(text) == 0 {
			t.Errorf("the recording: %d, %d bytes", code, len(text))
		}
	}
	idleLimit = time.Hour
	if code, text := ask("POST", "/api/start?id=again"); code != http.StatusOK {
		t.Fatal(text)
	}
	if resting() || running() == 0 || b.drill.id != id || !b.mystery {
		t.Errorf("started %s again as %s, a surprise: %v, with %d programs", id, b.drill.id, b.mystery, running())
	}
}

func TestQuittingClearsTheDrillsFiles(t *testing.T) {
	if onDesk {
		t.Skip("needs no machines")
	}
	b := newBoard(t)
	if err := b.start("one-sale"); err != nil {
		t.Fatal(err)
	}
	if err := b.remember(record{Solved: time.Now()}); err != nil {
		t.Fatal(err)
	}
	b.Close()
	if _, err := os.Stat(b.lab.dir); !os.IsNotExist(err) {
		t.Errorf("the folder with the logs and recordings is still there: %v", err)
	}
	if _, err := os.Stat(b.progress); err != nil {
		t.Error("the learner's record is gone:", err)
	}
}

// A learner leaves a terminal open and picks another drill.
func TestAnOpenTerminalKeepsWorking(t *testing.T) {
	if onDesk {
		t.Skip("needs no machines")
	}
	b := newBoard(t)
	before, err := os.Stat(b.lab.dir)
	if err != nil {
		t.Fatal("a terminal can't open before the first drill:", err)
	}
	if err := os.MkdirAll(b.lab.path("logs", "old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := b.start("one-sale"); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(b.lab.dir); err != nil || !os.SameFile(before, after) {
		t.Errorf("the lab's folder is another one now, so an open terminal is lost: %v", err)
	}
	if _, err := os.Stat(b.lab.path("logs", "old")); !os.IsNotExist(err) {
		t.Errorf("something from before is still there: %v", err)
	}
}

// If the lab's folder is a link, what it leads to isn't ours to empty.
func TestEmptyingDoesNotFollowLinks(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "photos", "holiday.jpg")
	if err := os.Mkdir(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l := &lab{dir: filepath.Join(root, "drill-lab")}
	if err := os.Symlink(filepath.Dir(file), l.dir); err != nil {
		t.Fatal(err)
	}
	if err := l.empty(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error("a file outside the lab is gone:", err)
	}
	if info, err := os.Lstat(l.dir); err != nil || !info.IsDir() {
		t.Errorf("the lab has no folder of its own: %v", err)
	}
}

func TestThePageSaysWhereTheTerminalIs(t *testing.T) {
	l := &lab{dir: "/lab/drill-lab"}
	for _, c := range []struct {
		name, screen string
		place        place
		where, enter string
	}{
		{"own computer", "", Here(false), "here", ""},
		{"own computer with a screen", ":0", Here(false), "here", ""},
		{"Docker, small", "", Here(true), "docker", "docker exec -it -u desk -w /lab/drill-lab payment-lab sh -l"},
		{"Docker, full", "", Machines(true), "docker", "docker exec -it -u desk -w /lab/drill-lab payment-lab-desk sh -l"},
		{"EVE-NG, small", ":0", Here(true), "desk", ""},
		{"EVE-NG, full", ":0", Machines(false), "desk", ""},
	} {
		t.Setenv("DISPLAY", c.screen)
		if where, enter := c.place.terminal(l); where != c.where || enter != c.enter {
			t.Errorf("%s: %q, %q", c.name, where, enter)
		}
	}
}

// A text opens the lab's tools with [[till]] and the like. The page only knows
// these, and a lesson without a switch has no switch report.
func TestEveryButtonInATextExists(t *testing.T) {
	page, err := web.ReadFile("web/board.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range all {
		for _, q := range d.questions {
			if d.lesson && (q.Title == "" || q.Read == "") {
				t.Errorf("%s: the step %q has no title or nothing to read", d.id, q.Ask)
			}
			for _, action := range append(q.Do, q.Read) {
				for _, found := range regexp.MustCompile(`\[\[(.*?)\]\]`).FindAllStringSubmatch(action, -1) {
					door := found[1]
					if door != "terminal" && !strings.Contains(string(page), door+": ['") {
						t.Errorf("%s: %q asks for %q, which the page can't open", d.id, q.Title, door)
					}
					if door == "switch" && !slices.Contains(d.parts(), switchPart) {
						t.Errorf("%s: %q asks for the switch report, but this lesson has no switch", d.id, q.Title)
					}
					if door == "shop" && !d.webShop {
						t.Errorf("%s: %q asks for the web shop, but there is none", d.id, q.Title)
					}
				}
			}
		}
	}
}
