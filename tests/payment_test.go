// Package tests runs the checkout SDK, gateway and bank together over real
// connections.
package tests

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"payment-outage-lab/bank"
	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
	"payment-outage-lab/gateway"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
)

const (
	goodCard  = "4111111111111111" // its chip checks the PIN
	bankCard  = "5555555555554444" // only the bank can check the PIN
	emptyCard = "4000000000000002"
	opening   = int64(1000_00)
	pin       = "739158"
)

var timing = gateway.Timing{
	Answer: 500 * time.Millisecond, Check: 400 * time.Millisecond, Idle: 100 * time.Millisecond, Retry: 20 * time.Millisecond,
}

// lab is one checkout, the payment processor and the bank. The checkout and the
// cards keep their files in dir.
type lab struct {
	bank     *bank.Server
	bankAddr string
	stopBank func()
	company  *gateway.Gateway
	member   string // the number that the payment processor signs on with, if any
	gateway  *httptest.Server
	keys     gateway.Keys
	posKeys  pos.Keys
	checkout *pos.Client
	cards    map[string]chip.Card
	dir      string
	used     string // the payment processor's file of used sale IDs, if it has one
	release  func() error
	logs     *lockedBuffer
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (l *lab) logger(part string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(l.logs, nil)).With("part", part)
}

func testKey(n byte) []byte { return bytes.Repeat([]byte{n}, 32) }

func start(t *testing.T) *lab {
	t.Helper()
	l := &lab{logs: &lockedBuffer{}, dir: t.TempDir(), cards: map[string]chip.Card{}}
	var accounts []bank.Account
	for i, number := range []string{goodCard, bankCard, emptyCard} {
		card := chip.Card{Number: number, PIN: pin, Key: testKey(byte(i + 1))}
		account := bank.Account{Number: number, PIN: pin, ChipKey: card.Key, Cents: opening}
		switch number {
		case bankCard:
			card.PIN = ""
		case emptyCard:
			account.Cents = 0
		}
		l.cards[number] = card
		accounts = append(accounts, account)
	}
	open, err := pos.SealingKey.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	l.keys = gateway.Keys{PadBase: testKey(8), BankPIN: testKey(9)}
	if l.keys.Open, err = open.Bytes(); err != nil {
		t.Fatal(err)
	}
	l.posKeys.Gateway = open.PublicKey().Bytes()
	if l.posKeys.Pad, err = pinlock.PadKey(l.keys.PadBase, "STORE001"); err != nil {
		t.Fatal(err)
	}
	l.bank = &bank.Server{Log: l.logger("bank"), PINKey: l.keys.BankPIN, Ledger: bank.NewLedger(accounts), HangUpAfter: 30 * time.Second}
	l.startBank(t, "127.0.0.1:0")
	l.startGateway(t)
	l.checkout = l.newCheckout(t, l.dir)
	return l
}

// newCheckout starts a checkout program on the files in dir.
func (l *lab) newCheckout(t *testing.T, dir string) *pos.Client {
	t.Helper()
	store, err := pos.OpenStore(filepath.Join(dir, "STORE001"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	pad, err := pinlock.NewPad("STORE001", l.posKeys.Pad, filepath.Join(dir, "pinpad.json"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := pos.SealingKey.NewPublicKey(l.posKeys.Gateway)
	if err != nil {
		t.Fatal(err)
	}
	return &pos.Client{
		GatewayURL: l.gateway.URL, GatewayKey: key, Terminal: "STORE001", HTTP: l.gateway.Client(),
		Pad: pad, Store: store, Limits: pos.Limits{PerSale: 50_00, Waiting: 60_00}, Log: l.logger("checkout"),
	}
}

// restartCheckout closes the checkout and starts it again on the same files.
func (l *lab) restartCheckout(t *testing.T) {
	t.Helper()
	if err := l.checkout.Store.Close(); err != nil {
		t.Fatal(err)
	}
	l.checkout = l.newCheckout(t, l.dir)
}

// forget empties the checkout's records, so it can send a sale ID again.
func (l *lab) forget(t *testing.T) {
	t.Helper()
	store, err := pos.OpenStore(filepath.Join(t.TempDir(), "STORE001"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	l.checkout.Store = store
}

// newCard makes a fresh copy of a card, with an empty memory.
func (l *lab) newCard(t *testing.T, number string) *chip.Chip {
	t.Helper()
	card, err := chip.Insert(l.cards[number], filepath.Join(t.TempDir(), "card.json"))
	if err != nil {
		t.Fatal(err)
	}
	return card
}

// insert puts a card in the reader. Its memory carries on from the last time.
func (l *lab) insert(t *testing.T, number string) *chip.Chip {
	t.Helper()
	card, err := chip.Insert(l.cards[number], filepath.Join(l.dir, "card-"+number[:4]+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func (l *lab) startBank(t *testing.T, addr string) {
	t.Helper()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	l.bankAddr = listener.Addr().String()
	l.stopBank = func() {
		l.expect(t, "bank line lost", func() { listener.Close() })
	}
	t.Cleanup(func() { listener.Close() })
	if l.gateway == nil {
		go l.bank.Serve(listener)
		return
	}
	l.expect(t, "bank line up", func() { go l.bank.Serve(listener) })
}

// expect does something and waits until it has been logged once more.
func (l *lab) expect(t *testing.T, text string, do func()) {
	t.Helper()
	before := strings.Count(l.logs.String(), text)
	do()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if strings.Count(l.logs.String(), text) > before {
			return
		}
	}
	t.Errorf("never logged %q", text)
}

func (l *lab) startGateway(t *testing.T) {
	t.Helper()
	var line *gateway.BankLine
	how := timing
	how.Member = l.member
	l.expect(t, "bank line up", func() { line = gateway.OpenBankLine(l.bankAddr, how, l.logger("gateway")) })
	t.Cleanup(line.Close)
	g, err := gateway.New(l.keys, line, l.logger("gateway"))
	if err != nil {
		t.Fatal(err)
	}
	if l.used != "" {
		if l.release != nil {
			l.release()
		}
		if err := g.Remember(l.used); err != nil {
			t.Fatal(err)
		}
		l.release = g.Close
	}
	g.Acquirer = "400001" // only a switch looks at it
	l.company, l.gateway = g, httptest.NewTLSServer(g.Handler())
	l.gateway.Client().Timeout = 2 * time.Second
	t.Cleanup(l.gateway.Close)
}

// restartGateway brings the payment processor back. It only knows what is in its
// file of used sale IDs.
func (l *lab) restartGateway(t *testing.T) {
	t.Helper()
	l.gateway.Close()
	l.startGateway(t)
	l.checkout.GatewayURL, l.checkout.HTTP = l.gateway.URL, l.gateway.Client()
}

// stopBankBeforeCancel takes the bank down after it has charged the sale but
// before the checkout's first cancel can reach it.
func (l *lab) stopBankBeforeCancel() {
	stop := sync.OnceFunc(l.stopBank)
	next := l.checkout.HTTP.Transport
	l.checkout.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/cancels" {
			stop()
		}
		return next.RoundTrip(r)
	})
}

func (l *lab) pay(t *testing.T, id, card string, cents int64) pos.Result {
	t.Helper()
	return l.payWithPIN(t, id, card, pin, cents)
}

func (l *lab) payWithPIN(t *testing.T, id, card, pin string, cents int64) pos.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, err := l.checkout.Pay(ctx, id, l.insert(t, card), pin, cents)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func (l *lab) wantBalance(t *testing.T, want int64) {
	t.Helper()
	if got := l.bank.Ledger.Balance(goodCard); got != want {
		t.Errorf("balance = %d cents, want %d", got, want)
	}
}

func wantStatus(t *testing.T, got pos.Result, want pos.Status) {
	t.Helper()
	if got.Status != want {
		t.Errorf("result = %+v, want status %q", got, want)
	}
}

func TestApprovedAndDeclined(t *testing.T) {
	t.Parallel()
	l := start(t)
	got := l.pay(t, pos.NewSaleID(), goodCard, 2000)
	wantStatus(t, got, pos.Approved)
	if got.Approval == "" {
		t.Error("approved sale has no approval code")
	}
	got = l.pay(t, pos.NewSaleID(), emptyCard, 2000)
	wantStatus(t, got, pos.Declined)
	if got.Code != cardmsg.InsufficientFunds {
		t.Errorf("code = %q, want %q", got.Code, cardmsg.InsufficientFunds)
	}
	l.wantBalance(t, opening-2000)
}

func TestSameSaleSentManyTimesChargesOnce(t *testing.T) {
	t.Parallel()
	l := start(t)
	id := pos.NewSaleID()
	var wg sync.WaitGroup
	for range 20 {
		checkout, card := l.newCheckout(t, t.TempDir()), l.newCard(t, goodCard)
		wg.Go(func() {
			if got, err := checkout.Pay(t.Context(), id, card, pin, 2000); err != nil || got.Status != pos.Approved {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
	wg.Wait()
	l.wantBalance(t, opening-2000)
}

func TestRepeatAfterGatewayRestartChargesOnce(t *testing.T) {
	t.Parallel()
	l := start(t)
	id := pos.NewSaleID()
	first := l.pay(t, id, goodCard, 2000)
	l.restartGateway(t)
	l.forget(t)
	if again := l.pay(t, id, goodCard, 2000); again != first {
		t.Errorf("repeat = %+v, want the first answer %+v", again, first)
	}
	l.wantBalance(t, opening-2000)
}

func TestReusedIDWithDifferentAmountIsRejected(t *testing.T) {
	t.Parallel()
	l := start(t)
	id := pos.NewSaleID()
	l.pay(t, id, goodCard, 2000)
	again := func(who string) {
		t.Helper()
		if got, err := l.checkout.Pay(t.Context(), id, l.insert(t, goodCard), pin, 9900); err == nil {
			t.Errorf("%s: got %+v, want an error", who, got)
		}
	}
	again("the checkout knows the ID")
	if h := l.checkout.Store.History(); len(h) != 1 || h[0].State != string(pos.Approved) || h[0].Cents != 2000 {
		t.Errorf("the report now says %+v", h)
	}
	l.forget(t)
	again("the payment processor knows the ID")
	l.restartGateway(t)
	again("the bank knows the ID")
	// The first sale must survive: a rejected request is never cancelled.
	l.wantBalance(t, opening-2000)
}

// The last four digits, and even the first six, can be the same on two cards.
func TestReusedIDWithAnotherCardIsRejected(t *testing.T) {
	t.Parallel()
	const twin = "4111112222221111"
	l := start(t)
	l.cards[twin] = chip.Card{Number: twin, PIN: pin, Key: testKey(4)}
	id := pos.NewSaleID()
	l.pay(t, id, goodCard, 2000)
	l.forget(t)
	if got, err := l.checkout.Pay(t.Context(), id, l.insert(t, twin), pin, 2000); err == nil {
		t.Errorf("another card got the first card's answer: %+v", got)
	}
	l.wantBalance(t, opening-2000)
}

// A sale whose ID can't be written down isn't sent, so the store may still sell
// offline.
func TestFullDiskAtThePaymentProcessorChargesNobody(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.used = filepath.Join(t.TempDir(), "data", "used-sales.json")
	l.restartGateway(t)
	if err := os.RemoveAll(filepath.Dir(l.used)); err != nil {
		t.Fatal(err)
	}
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 20_00), pos.Saved)
	l.wantBalance(t, opening)
	if err := os.Mkdir(filepath.Dir(l.used), 0o700); err != nil {
		t.Fatal(err)
	}
	l.wantDone(t, id+" approved")
	l.wantBalance(t, opening-20_00)
}

// Writing every sale again for each new one would wear out a disk.
func TestUsedSalesAreAddedToTheFile(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.used = filepath.Join(t.TempDir(), "used-sales.json")
	l.restartGateway(t)
	read := func() string {
		t.Helper()
		text, err := os.ReadFile(l.used)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	before, ids := read(), []string{pos.NewSaleID(), pos.NewSaleID()}
	for _, id := range ids {
		wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Approved)
		after := read()
		if added, ok := strings.CutPrefix(after, before); !ok || strings.Count(added, "\n") != 1 || !strings.Contains(added, id) {
			t.Errorf("after sale %s the file went from\n%s\nto\n%s", id, before, after)
		}
		before = after
	}

	// The power fails while a third sale is written down.
	if err := os.WriteFile(l.used, []byte(before+"\n{\"STORE001 CUTSHORT\":{\"card\":\"0a"), 0o600); err != nil {
		t.Fatal(err)
	}
	l.restartGateway(t)
	if text := read(); strings.Contains(text, "\n") || strings.Contains(text, "CUTSHORT") || !strings.Contains(text, ids[0]) || !strings.Contains(text, ids[1]) {
		t.Errorf("after a restart the file is\n%s", text)
	}
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 1000), pos.Approved)
	l.wantBalance(t, opening-2000-2000-1000)
}

func TestOnePaymentProcessorPerFile(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.used = filepath.Join(t.TempDir(), "used-sales.json")
	l.restartGateway(t)
	line := gateway.OpenBankLine(l.bankAddr, timing, l.logger("other gateway"))
	t.Cleanup(line.Close)
	other, err := gateway.New(l.keys, line, l.logger("other gateway"))
	if err != nil {
		t.Fatal(err)
	}
	if other.Remember(l.used) == nil {
		t.Error("two payment processors use the same file")
	}
}

func TestCardNumberInTheWrongPlaceStaysOutOfLogs(t *testing.T) {
	t.Parallel()
	l := start(t)
	resp, err := l.gateway.Client().Post(l.gateway.URL+"/v1/saved-sales", "application/json",
		strings.NewReader(`{"id":"ABCDEFGHJKLM","terminal":"`+goodCard+`","sealed":""}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if logs := l.logs.String(); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(logs, "can't be opened") || strings.Contains(logs, goodCard) {
		t.Errorf("answer %s, and the logs say:\n%s", resp.Status, logs)
	}
}

func TestLostBankReplyIsCancelled(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.bank.LoseReplies.Store(1)
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Cancelled)
	l.wantBalance(t, opening)
	if !strings.Contains(l.logs.String(), `"refunded":2000`) {
		t.Error("bank never charged and refunded the sale, so the test proved nothing")
	}
	l.forget(t)
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Cancelled)
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 2000), pos.Approved)
	l.wantBalance(t, opening-2000)
}

// The gateway approves the sale but its answer never gets back to the checkout.
func TestLostGatewayReplyIsCancelled(t *testing.T) {
	t.Parallel()
	l := start(t)
	var lost atomic.Bool
	next := l.checkout.HTTP.Transport
	l.checkout.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		resp, err := next.RoundTrip(r)
		if err == nil && lost.CompareAndSwap(false, true) {
			resp.Body.Close()
			return nil, io.ErrUnexpectedEOF
		}
		return resp, err
	})
	wantStatus(t, l.pay(t, pos.NewSaleID(), goodCard, 2000), pos.Cancelled)
	l.wantBalance(t, opening)
	if !strings.Contains(l.logs.String(), `"refunded":2000`) {
		t.Error("sale was never charged, so the test proved nothing")
	}
}

// The customer isn't kept waiting: the cancel is saved and sent later.
func TestCancelIsSavedUntilBankReturns(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.bank.LoseReplies.Store(1)
	l.stopBankBeforeCancel()
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Unknown)
	l.wantBalance(t, opening-2000) // still charged while the bank is away
	l.wantDone(t)
	l.restartCheckout(t)
	l.startBank(t, l.bankAddr)
	l.wantDone(t, id+" cancelled")
	l.wantBalance(t, opening)
	l.wantDone(t)
}

func TestCancelledSaleCanBeCancelledAgain(t *testing.T) {
	t.Parallel()
	l := start(t)
	id := pos.NewSaleID()
	wantStatus(t, l.pay(t, id, goodCard, 2000), pos.Approved)
	for range 2 {
		got, err := l.checkout.Cancel(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, got, pos.Cancelled)
	}
	l.wantBalance(t, opening)
}

// A slow network can deliver a cancel before the sale it cancels.
func TestSaleArrivingAfterItsCancelIsRefused(t *testing.T) {
	t.Parallel()
	l := start(t)
	id := pos.NewSaleID()
	l.bank.Ledger.Cancel("STORE001", id)
	if got := l.pay(t, id, goodCard, 2000); got.Code != cardmsg.InvalidSale {
		t.Errorf("code = %q, want %q", got.Code, cardmsg.InvalidSale)
	}
	l.wantBalance(t, opening)
}

func TestOneIDFollowsTheSaleAndCardNumbersStayOutOfLogs(t *testing.T) {
	t.Parallel()
	l := start(t)
	id := pos.NewSaleID()
	l.pay(t, id, goodCard, 2000)
	logs := l.logs.String()
	for _, part := range []string{"checkout", "gateway", "bank"} {
		if !strings.Contains(logs, `"part":"`+part+`","sale":"`+id+`"`) {
			t.Errorf("%s log does not mention sale %s", part, id)
		}
	}
	if strings.Contains(logs, goodCard) {
		t.Error("a full card number was logged")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// wantDone sends whatever is waiting and checks which sales were finished.
func (l *lab) wantDone(t *testing.T, want ...string) {
	t.Helper()
	done, err := l.checkout.SendSaved(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range done {
		got = append(got, d.ID+" "+string(d.Result.Status))
	}
	if !slices.Equal(got, want) {
		t.Errorf("finished sales = %q, want %q", got, want)
	}
}
