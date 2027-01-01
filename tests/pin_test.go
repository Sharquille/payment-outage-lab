package tests

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/moov-io/iso8583"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
)

func TestBankChecksPINAndBlocksAfterThreeWrong(t *testing.T) {
	t.Parallel()
	l := start(t)
	wantStatus(t, l.pay(t, pos.NewSaleID(), bankCard, 1000), pos.Approved)
	id := pos.NewSaleID()
	for range 5 { // the same sale again is not another guess
		l.forget(t)
		if got := l.payWithPIN(t, id, bankCard, "000000", 1000); got.Code != cardmsg.WrongPIN {
			t.Fatalf("got %+v, want code %s", got, cardmsg.WrongPIN)
		}
	}
	wantStatus(t, l.pay(t, pos.NewSaleID(), bankCard, 1000), pos.Approved) // a right PIN starts the count again
	for range 3 {
		if got := l.payWithPIN(t, pos.NewSaleID(), bankCard, "000000", 1000); got.Code != cardmsg.WrongPIN {
			t.Fatalf("got %+v, want code %s", got, cardmsg.WrongPIN)
		}
	}
	if got := l.pay(t, pos.NewSaleID(), bankCard, 1000); got.Code != cardmsg.PINBlocked {
		t.Errorf("right PIN on a blocked card: got %+v, want code %s", got, cardmsg.PINBlocked)
	}
	if got := l.bank.Ledger.Balance(bankCard); got != opening-2000 {
		t.Errorf("balance = %d, want %d", got, opening-2000)
	}
}

func TestCardChecksPINAndBlocksAfterThreeWrong(t *testing.T) {
	t.Parallel()
	l := start(t)
	for _, want := range []string{"wrong PIN, tries left: 2", "wrong PIN, tries left: 1", "wrong PIN, now blocked", "PIN blocked"} {
		// Each pay inserts the card afresh, so its memory has to last.
		got := l.payWithPIN(t, pos.NewSaleID(), goodCard, "000000", 1000)
		if got.Status != pos.Declined || got.Reason != want {
			t.Errorf("got %+v, want declined with %q", got, want)
		}
	}
	if got := l.pay(t, pos.NewSaleID(), goodCard, 1000); got.Reason != "PIN blocked" {
		t.Errorf("right PIN on a blocked card: got %+v", got)
	}
	if strings.Contains(l.logs.String(), "sale sent to bank") {
		t.Error("a sale with a wrong PIN left the checkout")
	}
}

// tap records everything that passes through to addr.
type tap struct {
	mu   sync.Mutex
	seen bytes.Buffer
}

func (p *tap) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seen.Write(b)
}

func (p *tap) take() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.seen.Reset()
	return bytes.Clone(p.seen.Bytes())
}

func (p *tap) start(t *testing.T, addr string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			in, err := listener.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", addr)
			if err != nil {
				in.Close()
				continue
			}
			go func() { io.Copy(io.MultiWriter(out, p), in); out.Close() }()
			go func() { io.Copy(in, out); in.Close() }()
		}
	}()
	return listener.Addr().String()
}

// A capture between the payment processor and the bank shows an encrypted PIN for one
// kind of card, and no PIN at all for the other. The PIN itself is in neither.
func TestCaptureShowsLockedPINOrNone(t *testing.T) {
	t.Parallel()
	l := start(t)
	line, web := &tap{}, &tap{}
	l.bankAddr = line.start(t, l.bankAddr)
	l.restartGateway(t)
	next := l.checkout.HTTP.Transport
	l.checkout.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		web.Write(body) // what the checkout sends, before HTTPS wraps it
		r.Body = io.NopCloser(bytes.NewReader(body))
		return next.RoundTrip(r)
	})

	sentPIN := func(card string) (string, []byte, []byte) {
		wantStatus(t, l.pay(t, pos.NewSaleID(), card, 1000), pos.Approved)
		raw, body := line.take(), web.take()
		m := findMessage(t, raw, cardmsg.Sale)
		for name, data := range map[string][]byte{"bank line": raw, "checkout request": body} {
			if bytes.Contains(data, []byte(pin)) {
				t.Errorf("the PIN is readable in the %s", name)
			}
		}
		return m.PIN, raw, body
	}

	first, _, body := sentPIN(bankCard)
	second, _, _ := sentPIN(bankCard)
	if len(first) != 32 || first == second {
		t.Errorf("encrypted PINs %q and %q should be 16 bytes each and differ", first, second)
	}
	if bytes.Contains(body, []byte(strings.ToLower(first))) || bytes.Contains(body, []byte(first)) {
		t.Error("the payment processor passed the PIN on without re-locking it")
	}
	none, _, body := sentPIN(goodCard)
	if none != "" || bytes.Contains(body, []byte(`"pin":`)) {
		t.Errorf("a chip-checked sale carried a PIN: %q, %s", none, body)
	}
}

// findMessage picks one message out of a capture, which also holds echo tests.
func findMessage(t *testing.T, raw []byte, kind string) cardmsg.Message {
	t.Helper()
	for len(raw) > 2 {
		size := 2 + int(binary.BigEndian.Uint16(raw))
		iso := iso8583.NewMessage(cardmsg.Spec)
		if err := iso.Unpack(raw[2:size]); err != nil {
			t.Fatal(err)
		}
		m, err := cardmsg.Unpack(iso)
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == kind {
			return m
		}
		raw = raw[size:]
	}
	t.Fatalf("no %s in the capture", kind)
	return cardmsg.Message{}
}

func TestPINPadNeverUsesAKeyTwice(t *testing.T) {
	t.Parallel()
	base, file := testKey(8), filepath.Join(t.TempDir(), "pinpad.json")
	key, err := pinlock.PadKey(base, "STORE001")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for range 5 { // five restarts
		pad, err := pinlock.NewPad("STORE001", key, file)
		if err != nil {
			t.Fatal(err)
		}
		for range 5 {
			locked, err := pad.Lock(pin, bankCard)
			if err != nil {
				t.Fatal(err)
			}
			if used[locked.KSN] {
				t.Fatalf("key %s used twice", locked.KSN)
			}
			used[locked.KSN] = true
		}
	}
}

func TestLockedPINOnlyOpensWhereItShould(t *testing.T) {
	t.Parallel()
	base, bankKey := testKey(8), testKey(9)
	key, err := pinlock.PadKey(base, "STORE001")
	if err != nil {
		t.Fatal(err)
	}
	pad, err := pinlock.NewPad("STORE001", key, filepath.Join(t.TempDir(), "pinpad.json"))
	if err != nil {
		t.Fatal(err)
	}
	locked, err := pad.Lock(pin, bankCard)
	if err != nil {
		t.Fatal(err)
	}
	block, err := pinlock.Relock(base, bankKey, "STORE001", locked, bankCard)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := pinlock.Open(bankKey, block, bankCard); err != nil || got != pin {
		t.Errorf("bank opened %q, %v; want the PIN", got, err)
	}
	for name, try := range map[string]func() (string, error){
		"another card":         func() (string, error) { return pinlock.Open(bankKey, block, goodCard) },
		"another key":          func() (string, error) { return pinlock.Open(testKey(7), block, bankCard) },
		"skipping the re-lock": func() (string, error) { return pinlock.Open(bankKey, locked.Block, bankCard) },
		"another terminal": func() (string, error) {
			return pinlock.Relock(base, bankKey, "STORE002", locked, bankCard)
		},
	} {
		if got, err := try(); err == nil && got == pin {
			t.Errorf("%s: the PIN opened", name)
		}
	}
}

// PINs and card numbers must not be left on the checkout's disk or in any log.
func TestNothingSecretIsLeftBehind(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.pay(t, pos.NewSaleID(), bankCard, 1000)
	l.payWithPIN(t, pos.NewSaleID(), bankCard, "918273", 1000)
	l.gateway.Close()
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 1000), pos.Saved)

	places := map[string]string{"logs": l.logs.String()}
	files := 0
	filepath.WalkDir(l.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		data, err := os.ReadFile(path)
		places[path] = string(data)
		return err
	})
	if files < 4 {
		t.Fatalf("found only %d files, so the test proves little", files)
	}
	for place, text := range places {
		for _, secret := range []string{pin, "918273", goodCard, bankCard} {
			if strings.Contains(text, secret) {
				t.Errorf("%q found in %s", secret, place)
			}
		}
	}
}
