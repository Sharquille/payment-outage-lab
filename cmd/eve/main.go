// Command eve opens the lab that runs in EVE-NG in this computer's browser. Run
// it with scripts/eve.sh.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"payment-outage-lab/safefile"
)

const (
	docker = "docker -H tcp://127.0.0.1:4243 " // EVE-NG Pro's own address for it
	page   = "http://127.0.0.1:8090/"

	maxRecording = 300 << 20 // the lab itself stops at 200 MB, without the keys
)

func main() {
	if len(os.Args) != 2 || strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintln(os.Stderr, "use: scripts/eve.sh [server]")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "eve:", err)
		os.Exit(1)
	}
}

func run(server string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	desk, err := findDesk(server)
	if err != nil {
		return err
	}
	lab := through(func(address string) (net.Conn, error) { return dial(server, desk, address) })
	till, report := "checkout:8080", "switch:8092"
	if apart, err := separate(lab); err != nil {
		return fmt.Errorf("the desk isn't ready yet, so try again in a minute: %w", err)
	} else if !apart { // the small lab runs everything on the desk
		till, report = "127.0.0.1:8080", "127.0.0.1:8092"
	}

	terminal := "ssh -t " + server + " " + docker + "exec -it -u desk -w /lab/drill-lab " + desk + " sh"
	failed := make(chan error, 3)
	for address, handler := range map[string]http.Handler{
		"127.0.0.1:8090": board(lab, terminal, "captures", openWireshark, openTerminal), "127.0.0.1:8080": relay(lab, till, nil), "127.0.0.1:8092": relay(lab, report, nil),
	} {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			return fmt.Errorf("if the lab is also open on this computer, stop that one first: %w", err)
		}
		s := &http.Server{Handler: local(handler), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
		defer s.Close()
		go func() { failed <- s.Serve(listener) }()
	}
	fmt.Println("The lab in EVE-NG:", page)
	fmt.Println("For a terminal on the desk:", terminal)
	fmt.Println("Press Ctrl-C to stop. The lab keeps running.")
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	exec.Command(opener, page).Run() // the address is on the screen if this fails
	select {
	case <-ctx.Done():
		return nil
	case err := <-failed:
		return err
	}
}

// through returns a transport that makes its connections with dial.
func through(dial func(address string) (net.Conn, error)) *http.Transport {
	return &http.Transport{
		// nc doesn't say when the lab closes its end, so a request on an old
		// connection would wait for ever after a case restarts the till.
		DisableKeepAlives: true,
		// A frozen program keeps its connection open and never answers. The
		// longest check takes about a minute.
		ResponseHeaderTimeout: 2 * time.Minute,
		// Each connection is a login, and ssh servers refuse some when more than
		// ten start at once. This is for each of the three pages.
		MaxConnsPerHost: 3,
		DialContext:     func(_ context.Context, _, address string) (net.Conn, error) { return dial(address) },
	}
}

func ssh(server, command string) *exec.Cmd {
	// The last two notice a lost connection, such as after a laptop has slept.
	return exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3", server, command)
}

// findDesk returns the ID of the desk's container.
func findDesk(server string) (string, error) {
	cmd := ssh(server, docker+"ps -q | xargs -r "+docker+"inspect -f '{{.Id}} {{.Config.Image}}'")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("can't reach %s with ssh. Is it on, and your VPN if you use one? %w", server, err)
	}
	return pickDesk(string(out))
}

func pickDesk(containers string) (string, error) {
	var found []string
	for line := range strings.Lines(containers) {
		if id, image, _ := strings.Cut(line, " "); strings.HasPrefix(image, "payment-lab-desk:") {
			found = append(found, id[:min(12, len(id))])
		}
	}
	switch len(found) {
	case 0:
		return "", errors.New("the lab isn't running. Start all its machines in EVE-NG first")
	case 1:
		return found[0], nil
	}
	return "", errors.New("more than one lab with a desk is running. Stop the others first")
}

// dial connects to an address as the desk sees it. The desk has no address on
// the server's own network, so every connection is a program inside it.
func dial(server, desk, address string) (net.Conn, error) {
	return connect(ssh(server, docker+"exec -i -u desk "+desk+" nc "+strings.Replace(address, ":", " ", 1)))
}

// connect starts a program and returns its input and output as a connection. It
// closes when the program ends, such as when a part of the lab restarts.
func connect(cmd *exec.Cmd) (net.Conn, error) {
	near, far := net.Pipe()
	cmd.Stdout = far
	// Not cmd.Stdin: Wait would then wait for the browser to send more.
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		io.Copy(input, far) // until the browser leaves
		input.Close()
		time.AfterFunc(5*time.Second, func() { cmd.Process.Kill() }) // nc waits for the lab, which may be frozen
	}()
	go func() {
		cmd.Wait()
		far.Close()
	}()
	return near, nil
}

// separate reports whether every part of the lab has its own machine.
func separate(lab http.RoundTripper) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", page+"api/state", nil)
	if err != nil {
		return false, err
	}
	// Not http.Get: that follows redirects, and the address becomes part of a
	// command on the server.
	resp, err := lab.RoundTrip(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var state struct{ Apart bool }
	return state.Apart, json.NewDecoder(resp.Body).Decode(&state)
}

// links changes what is only true on the desk's own screen. Its links use names
// that only the lab knows, and its terminal is on that screen. A quote inside a
// case's text is written \", so these can't change the text.
func links(terminal string) *strings.Replacer {
	enter, _ := json.Marshal(terminal)
	opens := fmt.Sprintf(`"opens":%t`, runtime.GOOS == "darwin") // see openTerminal
	return strings.NewReplacer(
		`"till":"http://checkout:`, `"till":"http://127.0.0.1:`,
		`"report":"http://switch:`, `"report":"http://127.0.0.1:`,
		`"terminal":"desk"`, `"terminal":"away"`, `"opens":true`, opens, `"enter":""`, `"enter":`+string(enter),
	)
}

// board is the lab's page. Its two buttons that open a window would do that on
// the desk's own screen. Here Wireshark opens a copy of the recording on this
// computer, and so does the terminal, with a way into the desk.
func board(lab http.RoundTripper, terminal, folder string, open, enter func(string) error) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", relay(lab, "127.0.0.1:8090", links(terminal)))
	mux.HandleFunc("POST /api/terminal", func(w http.ResponseWriter, _ *http.Request) {
		if err := enter(terminal); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		io.WriteString(w, "null")
	})
	mux.HandleFunc("POST /api/wireshark", func(w http.ResponseWriter, r *http.Request) {
		file, err := saveRecording(lab, r, folder)
		if err == nil {
			err = open(file)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(file)
	})
	// Without this, any website open in the same browser could press the button.
	return http.NewCrossOriginProtection().Handler(mux)
}

// saveRecording downloads the recording that the button asks for.
func saveRecording(lab http.RoundTripper, r *http.Request, folder string) (string, error) {
	ask := url.Values{"at": {r.FormValue("at")}, "keys": {r.FormValue("keys")}}
	req, err := http.NewRequestWithContext(r.Context(), "GET", page+"packets?"+ask.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := lab.RoundTrip(req)
	if err != nil {
		return "", fmt.Errorf("the lab isn't answering: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		why, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", errors.New(strings.TrimSpace(string(why)))
	}
	_, named, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	if err != nil {
		return "", fmt.Errorf("the lab sent a recording without a name: %w", err)
	}
	file, err := filepath.Abs(filepath.Join(folder, filepath.Base(named["filename"])))
	if err != nil {
		return "", err
	}
	if err := safefile.Folder(folder); err != nil {
		return "", err
	}
	// Bit by bit, because a recording can be larger than this computer has room
	// for in its memory.
	out, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, http.MaxBytesReader(nil, resp.Body, maxRecording))
	if err = errors.Join(err, out.Close()); err != nil {
		os.Remove(file)
		return "", fmt.Errorf("the recording didn't arrive whole, so try again: %w", err)
	}
	return file, nil
}

func openWireshark(file string) error {
	if out, err := exec.Command("scripts/wireshark.sh", file).CombinedOutput(); err != nil {
		return fmt.Errorf("saved as %s, but Wireshark didn't open: %s", file, out)
	}
	return nil
}

// openTerminal opens a window on a Mac that runs a command. The window can only
// be given a file, so that is what it gets, and the file deletes itself.
func openTerminal(command string) error {
	file, err := os.CreateTemp("", "payment-lab-*.command")
	if err != nil {
		return err
	}
	_, err = file.WriteString("#!/bin/sh\nrm -f \"$0\"\nexec " + command + "\n")
	if err = errors.Join(err, file.Chmod(0o700), file.Close()); err == nil {
		err = exec.Command("open", "-a", "Terminal", file.Name()).Run()
	}
	if err != nil {
		os.Remove(file.Name())
		return fmt.Errorf("no terminal opened: %w", err)
	}
	return nil
}

// local refuses everyone but this computer's own pages. Without it, a website
// could point its own name here and use the lab.
func local(pages http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host, _, _ := net.SplitHostPort(r.Host); host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "open this page at 127.0.0.1", http.StatusForbidden)
			return
		}
		pages.ServeHTTP(w, r)
	})
}

// relay passes a page on to this computer's browser, with some of its text
// changed if links isn't nil.
func relay(lab http.RoundTripper, target string, links *strings.Replacer) http.Handler {
	return &httputil.ReverseProxy{
		Transport: lab,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: target})
			r.Out.Host = r.In.Host // the lab compares it with the page that asks
		},
		ModifyResponse: func(resp *http.Response) error {
			if links == nil || resp.Request.URL.Path != "/api/state" {
				return nil
			}
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			body = []byte(links.Replace(string(body)))
			resp.Body = io.NopCloser(bytes.NewReader(body))
			resp.ContentLength = int64(len(body))
			resp.Header.Del("Content-Length")
			return err
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "This part of the lab isn't answering. Start a lesson or a case first, or restart this part on the lab's page. Then reload.", http.StatusBadGateway)
		},
	}
}
