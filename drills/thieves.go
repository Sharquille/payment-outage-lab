package drills

// SPOILERS: the pretend thieves of the security drills. They only ever talk to
// the lab, and only use made-up cards.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/chip"
	"payment-outage-lab/pos"
)

// madeUpCard returns a number no bank uses: none starts with 9999.
func madeUpCard() string { return fmt.Sprintf("9999%012d", mrand.Int64N(1_000_000_000_000)) }

// visitor trusts the lab's certificates but has none of its own.
type visitor struct {
	client *http.Client
	from   string // the machine it calls from
}

func newVisitor(r *run, from string) visitor {
	roots := x509.NewCertPool()
	if ca, err := os.ReadFile(r.path("certs", "ca.pem")); err == nil {
		roots.AppendCertsFromPEM(ca)
	}
	return visitor{&http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13},
		// The client's own limit gives up waiting, but leaves the connection.
		DialContext:         (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second,
		IdleConnTimeout:     10 * time.Second,
	}}, from}
}

// askCompany sends a sale straight to the payment processor, without a card terminal. The
// card's signature is nonsense, so the bank never pays for it.
func (r *run) askCompany(who visitor, terminal, card string, cents int64) (id string, result pos.Result, err error) {
	id = pos.NewSaleID()
	signature := make([]byte, 8)
	rand.Read(signature)
	body, err := json.Marshal(pos.SaleRequest{
		ID: id, Terminal: terminal, Card: card, Amount: cents,
		Proof: chip.Proof{
			Decision: chip.AskBank, PINCheck: chip.PINCheckedHere, Amount: fmt.Sprintf("%012d", cents), Counter: "0001",
			Random: hex.EncodeToString(signature[:4]), Code: hex.EncodeToString(signature),
		},
	})
	if err != nil {
		return id, result, err
	}
	address, err := r.place.from(who.from, r.at("company"))
	if err != nil {
		return id, result, err
	}
	resp, err := who.client.Post("https://"+address+"/v1/sales", "application/json", bytes.NewReader(body))
	if err != nil {
		return id, result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return id, result, errors.New(resp.Status)
	}
	return id, result, json.NewDecoder(resp.Body).Decode(&result)
}

// robber tries card numbers until it finds real ones.
type robber struct {
	terminal, target      string
	tried, accepted, hits atomic.Int64
	stop                  func()
	hurry                 chan bool // gives it ten more minutes at full speed
}

// robberHour is how long it keeps its speed. After that it tries twice a minute,
// so a drill that is left open for days doesn't fill the disks and the memory.
var robberHour = time.Hour

func startRobber(r *run) *robber {
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	real := []string{"4111111111111111", "5555555555554444", "4000000000000002"}
	b := &robber{
		terminal: fmt.Sprintf("KIOSK%03d", mrand.IntN(1000)),
		target:   real[mrand.IntN(len(real))],
		stop:     func() { cancel(); <-stopped },
		hurry:    make(chan bool, 1),
	}
	who := newVisitor(r, internet)
	go func() {
		defer close(stopped)
		fast := time.Now().Add(robberHour)
		for n := 1; ctx.Err() == nil; n++ {
			card := madeUpCard()
			if n%6 == 0 {
				card = b.target
			}
			_, result, err := r.askCompany(who, b.terminal, card, 100)
			if err == nil && result.Status != pos.Offline {
				b.accepted.Add(1)
				if result.Code != cardmsg.UnknownCard {
					b.hits.Add(1)
				}
			}
			b.tried.Add(1)
			pause := 700 * time.Millisecond
			if b.hits.Load() > 0 && time.Now().After(fast) {
				pause = 30 * time.Second
			}
			select {
			case <-ctx.Done():
			case <-b.hurry:
				if more := time.Now().Add(10 * time.Minute); more.After(fast) {
					fast = more
				}
			case <-time.After(pause):
			}
		}
	}()
	return b
}

// relay passes everything on to the bank, and could read all of it.
type relay struct {
	open func() int // lines passing through now
	stop func()
}

// wire is a relay on this computer.
type wire struct {
	listener net.Listener
	mu       sync.Mutex
	conns    map[net.Conn]bool
}

func startRelay(from, to string) (*relay, error) {
	listener, err := net.Listen("tcp", from)
	if err != nil {
		return nil, err
	}
	s := &wire{listener: listener, conns: map[net.Conn]bool{}}
	go func() {
		for {
			in, err := listener.Accept()
			if err != nil {
				return
			}
			go s.pass(in, to)
		}
	}()
	return &relay{open: s.open, stop: s.stop}, nil
}

func (s *wire) open() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

func (s *wire) pass(in net.Conn, to string) {
	defer in.Close()
	out, err := net.DialTimeout("tcp", to, 10*time.Second)
	if err != nil {
		return
	}
	defer out.Close()
	s.mu.Lock()
	s.conns[in] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, in)
		s.mu.Unlock()
	}()
	ended := make(chan struct{}, 2)
	for _, way := range [][2]net.Conn{{in, out}, {out, in}} {
		go func() { io.Copy(way[0], way[1]); ended <- struct{}{} }()
	}
	<-ended
}

func (s *wire) stop() {
	s.listener.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.conns {
		conn.Close()
	}
}

// answersPlainly tries to talk to a bank without encryption, from the machine
// that uses it.
func (r *run) answersPlainly(bank, user string) bool {
	address, err := r.place.from(user, r.at(bank))
	if err != nil {
		return false
	}
	answered := make(chan bool, 1)
	go func() {
		conn, err := cardmsg.Dialer(address)
		if err != nil || conn.Connect() != nil {
			answered <- false
			return
		}
		defer conn.Close()
		hello, err := cardmsg.Pack(cardmsg.Message{
			Type: cardmsg.LineCheck, LineCheck: cardmsg.EchoTest, Trace: "000001", SentAt: time.Now().UTC().Format("0102150405"),
		})
		if err != nil {
			answered <- false
			return
		}
		_, err = conn.Send(hello)
		answered <- err == nil
	}()
	select {
	case yes := <-answered:
		return yes
	case <-time.After(3 * time.Second):
		return false
	}
}
