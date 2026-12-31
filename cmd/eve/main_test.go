package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"payment-outage-lab/drills"
)

func TestRelay(t *testing.T) {
	const state = `{"window":true,"terminal":"desk","enter":"","till":"http://checkout:8080/","now":{"hint":"curl \"http://checkout:8080/\"","report":"http://switch:8092/"}}`
	var asked string
	lab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Host
		io.WriteString(w, state)
	}))
	defer lab.Close()
	get := func(host, path string) (int, string) {
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		w := httptest.NewRecorder()
		local(relay(http.DefaultTransport, strings.TrimPrefix(lab.URL, "http://"), links("ssh -t there"))).ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	const want = `{"window":true,"terminal":"away","enter":"ssh -t there","till":"http://127.0.0.1:8080/","now":{"hint":"curl \"http://checkout:8080/\"","report":"http://127.0.0.1:8092/"}}`
	if code, body := get("127.0.0.1:8090", "/api/state"); code != 200 || body != want {
		t.Errorf("state: %d %s", code, body)
	}
	if asked != "127.0.0.1:8090" {
		t.Errorf("the lab saw the host %q", asked)
	}
	if _, body := get("127.0.0.1:8090", "/packets"); body != state {
		t.Errorf("another page was changed: %s", body)
	}
	// The real desk must still say it in the words that are replaced.
	desk, err := drills.New(t.TempDir(), drills.Ports{}, drills.Machines(false))
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	w := httptest.NewRecorder()
	desk.Handler().ServeHTTP(w, httptest.NewRequest("GET", page+"api/state", nil))
	real := links("ssh -t there").Replace(w.Body.String())
	for _, words := range []string{`"terminal":"away"`, `"enter":"ssh -t there"`, `"opens":` + strconv.FormatBool(runtime.GOOS == "darwin"), `"till":"http://127.0.0.1:`} {
		if !strings.Contains(real, words) {
			t.Errorf("the page doesn't say %s: %s", words, real)
		}
	}
	asked = ""
	if code, _ := get("evil.example:8090", "/"); code != http.StatusForbidden || asked != "" {
		t.Errorf("a website's own name got %d and reached the lab as %q", code, asked)
	}
}

func TestPickDesk(t *testing.T) {
	const other, desk = "111111111111aaaa payment-lab-bank:0.6.2\n", "222222222222bbbb payment-lab-desk:0.6.2\n"
	for containers, want := range map[string]string{"": "", other: "", other + desk: "222222222222", desk + desk: ""} {
		if got, err := pickDesk(containers); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: got %q, %v", containers, got, err)
		}
	}
}

func TestConnect(t *testing.T) {
	// The program ends first, as when a case restarts the card terminal. The browser has
	// sent nothing and must still hear about it.
	c, err := connect(exec.Command("true"))
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("after the program ended: %v", err)
	}

	// The browser ends first, so the program must too.
	cmd := exec.Command("cat")
	if c, err = connect(cmd); err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "hello")
	got := make([]byte, 5)
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "hello" {
		t.Errorf("got %q, %v", got, err)
	}
	c.Close()
	for range 50 {
		if cmd.Process.Signal(syscall.Signal(0)) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("the program kept running after the browser left")
}

// A frozen lab keeps nc waiting, even when the browser has gone.
func TestConnectStopsAStuckProgram(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	c, err := connect(cmd)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	for range 80 {
		if cmd.Process.Signal(syscall.Signal(0)) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("the program is still running")
}

// The address becomes part of a command on the server, so the lab must not be
// able to choose it.
func TestSeparateIgnoresRedirects(t *testing.T) {
	lab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://$(reboot):80/")
		w.WriteHeader(http.StatusFound)
	}))
	defer lab.Close()
	var asked []string
	_, err := separate(through(func(address string) (net.Conn, error) {
		asked = append(asked, address)
		return net.Dial("tcp", strings.TrimPrefix(lab.URL, "http://"))
	}))
	if err == nil || len(asked) != 1 || asked[0] != "127.0.0.1:8090" {
		t.Errorf("connected to %q, %v", asked, err)
	}
}

func TestThrough(t *testing.T) {
	till := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(50 * time.Millisecond)
	}))
	defer till.Close()
	var made, open, most atomic.Int32
	lab := through(func(address string) (net.Conn, error) {
		made.Add(1)
		most.Store(max(most.Load(), open.Add(1)))
		c, err := net.Dial("tcp", address)
		return closing{c, func() { open.Add(-1) }}, err
	})
	var all sync.WaitGroup
	for range 12 {
		all.Go(func() {
			resp, err := (&http.Client{Transport: lab}).Get(till.URL)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		})
	}
	all.Wait()
	if made.Load() != 12 || most.Load() > 3 {
		t.Errorf("12 requests used %d connections, %d at once", made.Load(), most.Load())
	}
}

type closing struct {
	net.Conn
	closed func()
}

func (c closing) Close() error {
	c.closed()
	return c.Conn.Close()
}

func TestWiresharkButton(t *testing.T) {
	name, status := "one-sale-bank-20261226-120000.pcapng", http.StatusOK
	var asked, size string
	desk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Method + " " + r.URL.String()
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		if size != "" {
			w.Header().Set("Content-Length", size)
		}
		w.WriteHeader(status)
		io.WriteString(w, "packets")
	}))
	defer desk.Close()
	lab := through(func(string) (net.Conn, error) { return net.Dial("tcp", desk.Listener.Addr().String()) })
	folder := filepath.Join(t.TempDir(), "captures")
	var opened string
	var failure error
	press := func(origin string) (int, string) {
		opened, asked = "", ""
		r := httptest.NewRequest("POST", page+"api/wireshark", strings.NewReader("keys=yes&at=bank"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		local(board(lab, "", folder, func(file string) error { opened = file; return failure }, nil)).ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	const own = "http://127.0.0.1:8090"

	file := filepath.Join(folder, name)
	if code, body := press(own); code != http.StatusOK || body != `"`+file+`"` || opened != file {
		t.Errorf("got %d %s and opened %q", code, body, opened)
	}
	if asked != "GET /packets?at=bank&keys=yes" {
		t.Errorf("asked the lab for %q", asked)
	}
	if saved, err := os.ReadFile(file); string(saved) != "packets" {
		t.Errorf("saved %q, %v", saved, err)
	}

	if code, _ := press("https://evil.example"); code != http.StatusForbidden || asked != "" || opened != "" {
		t.Errorf("another website got %d, asked for %q and opened %q", code, asked, opened)
	}
	failure = errors.New("Wireshark isn't installed")
	if code, body := press(own); code != http.StatusConflict || body != failure.Error() {
		t.Errorf("without Wireshark: %d %s", code, body)
	}
	name = "../../outside.pcap"
	if press(own); opened != filepath.Join(folder, "outside.pcap") {
		t.Errorf("a name with a path was saved as %s", opened)
	}
	size = "100" // of which only a few arrive
	if code, _ := press(own); code != http.StatusConflict || opened != "" {
		t.Errorf("half a recording: %d, opened %q", code, opened)
	}
	if _, err := os.Stat(filepath.Join(folder, "outside.pcap")); !os.IsNotExist(err) {
		t.Errorf("half a recording stays behind: %v", err)
	}
	size = ""
	status = http.StatusConflict // no lesson or case is open
	if code, body := press(own); code != http.StatusConflict || body != "packets" || opened != "" {
		t.Errorf("when the lab refuses: %d %s, opened %q", code, body, opened)
	}
}

// The page's terminal button opens a window on this computer, for its own page
// only.
func TestTerminalOpensHere(t *testing.T) {
	var entered string
	var failure error
	press := func(origin string) (int, string) {
		entered = ""
		r := httptest.NewRequest("POST", page+"api/terminal", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		local(board(nil, "ssh -t there", "", nil, func(command string) error { entered = command; return failure })).ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if code, body := press("http://127.0.0.1:8090"); code != http.StatusOK || body != "null" || entered != "ssh -t there" {
		t.Errorf("got %d %s and typed %q", code, body, entered)
	}
	if code, _ := press("https://evil.example"); code != http.StatusForbidden || entered != "" {
		t.Errorf("another website got %d and typed %q", code, entered)
	}
	failure = errors.New("no terminal opened")
	if code, body := press("http://127.0.0.1:8090"); code != http.StatusConflict || body != failure.Error() {
		t.Errorf("without a terminal: %d %s", code, body)
	}
}
