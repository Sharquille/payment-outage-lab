// Command pos is a simple checkout built on the pos SDK.
//
//	pos pay -card approve -pin 1234 -amount 20.00
//	pos shop -every 5s
//	pos till -listen 127.0.0.1:8080
//	pos cancel -id <sale ID>
//	pos send
//	pos list
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"payment-outage-lab/chip"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
	"payment-outage-lab/safefile"
	"payment-outage-lab/till"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pos:", err)
		os.Exit(1)
	}
}

// secrets is what labcert made for this checkout and its pretend customers.
type secrets struct {
	roots *x509.CertPool
	own   []tls.Certificate // shows the payment processor which checkout this is
	keys  pos.Keys
	cards []chip.Card
}

func run(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"pay", "shop", "till", "cancel", "send", "list"}, args[0]) {
		return errors.New("use: pos pay | shop | till | cancel | send | list (add -h for options)")
	}
	command := args[0]
	flags := flag.NewFlagSet("pos "+command, flag.ExitOnError)
	gatewayURL := flags.String("gateway", "https://localhost:8443", "payment processor address")
	certs := flags.String("certs", "certs", "folder made by labcert")
	data := flags.String("data", "data", "folder for offline sales and the cards' memory")
	terminal := flags.String("terminal", "STORE001", "this checkout's ID")
	id := flags.String("id", "", "sale ID (pay makes a new one if empty)")
	cardName := flags.String("card", "approve", "test card: approve, bankpin or decline (shop takes a list, and uses them in turn)")
	pin := flags.String("pin", "1234", "PIN the customer types")
	amount := flags.String("amount", "20.00", "amount in dollars")
	every := flags.Duration("every", 5*time.Second, "pause between sales (shop only)")
	listen := flags.String("listen", "127.0.0.1:8080", "address of the card terminal's web page (till only)")
	perSale := flags.String("offline-sale-limit", "50.00", "largest sale allowed offline, in dollars")
	waiting := flags.String("offline-total-limit", "200.00", "most money that may wait to be sent, in dollars")
	tapLimit := flags.String("tap-limit", "0", "largest sale that a customer may tap, without a PIN, in dollars; 0 turns taps off (till only)")
	tlsKeys := flags.String("tls-keys", "", "write the HTTPS session keys here, so Wireshark can unlock a recording (practice only)")
	settingsServer := flags.String("settings-server", "", "address to fetch settings from")
	webShop := flags.String("web-shop", "", "folder with the web shop's payment page (till only)")
	webShopPolicy := flags.String("web-shop-policy", "", "what customers' browsers may load, and where they may send, as a Content-Security-Policy")
	webShopConfirm := flags.Bool("web-shop-confirm", false, "ask customers of the web shop to confirm the order in their bank's app")
	settingsKey := flags.String("settings-key", "", "refuse settings that weren't signed with the partner of this key")
	flags.Parse(args[1:])
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cents, err1 := parseDollars(*amount)
	perSaleCents, err2 := parseDollars(*perSale)
	waitingCents, err3 := parseDollars(*waiting)
	tapCents, err4 := int64(0), error(nil)
	if *tapLimit != "0" {
		tapCents, err4 = parseDollars(*tapLimit)
	}
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return err
	}
	store, err := pos.OpenStore(filepath.Join(*data, *terminal))
	if err != nil {
		return err
	}
	defer store.Close()
	if command == "list" {
		return list(store)
	}

	s, err := load(*certs, *terminal)
	for err != nil && (command == "shop" || command == "till") && ctx.Err() == nil {
		// EVE-NG delivers the files just after the machine starts.
		pause(ctx, time.Second)
		s, err = load(*certs, *terminal)
	}
	if err != nil {
		return err
	}
	gatewayKey, err := pos.SealingKey.NewPublicKey(s.keys.Gateway)
	if err != nil {
		return err
	}
	pad, err := pinlock.NewPad(*terminal, s.keys.Pad, filepath.Join(*data, *terminal, "pinpad.json"))
	if err != nil {
		return err
	}
	web := httpClient(s.roots, s.own)
	if *tlsKeys != "" {
		f, err := os.OpenFile(*tlsKeys, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		web.Transport.(*http.Transport).TLSClientConfig.KeyLogWriter = keyFile{f}
	}
	client := &pos.Client{
		GatewayURL: *gatewayURL,
		GatewayKey: gatewayKey,
		Terminal:   *terminal,
		HTTP:       web,
		Pad:        pad,
		Store:      store,
		Limits:     pos.Limits{PerSale: perSaleCents, Waiting: waitingCents, Tap: tapCents},
		Log:        slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("part", "checkout"),
	}

	client.Settings.Server = *settingsServer
	if *settingsKey != "" {
		if err := safefile.Read(*settingsKey, &client.Settings.Signer); err != nil {
			return err
		}
		if len(client.Settings.Signer) != ed25519.PublicKeySize {
			return fmt.Errorf("%s is not a settings key", *settingsKey)
		}
	}

	switch command {
	case "cancel":
		result, err := client.Cancel(ctx, *id)
		return report(*id, result, err)
	case "send":
		if err := send(ctx, client); err != nil {
			return err
		}
		return list(store)
	case "till":
		return serve(ctx, client, s.cards, till.Shop{Folder: *webShop, Policy: *webShopPolicy, Confirm: *webShopConfirm}, *data, *listen)
	}

	var cards []*chip.Chip
	inserted := map[string]*chip.Chip{} // a card that is named twice is still one card
	for name := range strings.SplitSeq(*cardName, ",") {
		i := slices.IndexFunc(s.cards, func(c chip.Card) bool { return c.Name == name })
		if i < 0 {
			return fmt.Errorf("unknown test card %q", name)
		}
		if inserted[name] == nil {
			card, err := insert(s.cards[i], *data)
			if err != nil {
				return err
			}
			inserted[name] = card
		}
		cards = append(cards, inserted[name])
	}
	if *id == "" {
		*id = pos.NewSaleID()
	}
	for customer := 0; ; customer++ {
		result, err := client.Pay(ctx, *id, cards[customer%len(cards)], *pin, cents)
		if err := report(*id, result, err); err != nil {
			return err
		}
		if result.Code != "" && result.Status != pos.Offline { // the bank answered, so the line is up
			if err := send(ctx, client); err != nil {
				return err
			}
		}
		if command == "shop" {
			pause(ctx, *every)
		}
		if command == "pay" || ctx.Err() != nil {
			return nil
		}
		*id = pos.NewSaleID()
	}
}

// keyFile holds the keys of about 18,000 connections. That is more than a day of
// them, and longer than anybody records.
type keyFile struct{ *os.File }

const maxKeys = 16 << 20

func (f keyFile) Write(p []byte) (int, error) {
	if info, err := f.Stat(); err != nil || info.Size() > maxKeys {
		return len(p), nil // a connection fails if its keys can't be written
	}
	return f.File.Write(p)
}

func insert(card chip.Card, data string) (*chip.Chip, error) {
	return chip.Insert(card, filepath.Join(data, "card-"+card.Name+".json"))
}

// serve runs the card terminal's web page until ctx ends. A sale caught halfway is on the
// disk, and is cancelled at the next start.
func serve(ctx context.Context, client *pos.Client, cards []chip.Card, shop till.Shop, data, addr string) error {
	inserted := map[string]*chip.Chip{}
	for _, card := range cards {
		c, err := insert(card, data)
		if err != nil {
			return err
		}
		inserted[card.Name] = c
	}
	page := till.New(client, inserted)
	page.Shop = shop
	go page.Run(ctx, 2*time.Second)
	server := &http.Server{Addr: addr, Handler: page.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	defer context.AfterFunc(ctx, func() { server.Close() })()
	client.Log.Info("till open", "addr", addr)
	if err := server.ListenAndServe(); ctx.Err() == nil {
		return err
	}
	return nil
}

func load(dir, terminal string) (s secrets, err error) {
	s.roots, err = loadCA(filepath.Join(dir, "ca.pem"))
	// Only needed if the payment processor checks who is calling.
	if own, err := tls.LoadX509KeyPair(filepath.Join(dir, terminal+".pem"), filepath.Join(dir, terminal+"-key.pem")); err == nil {
		s.own = []tls.Certificate{own}
	}
	return s, errors.Join(err,
		safefile.Read(filepath.Join(dir, terminal+".json"), &s.keys),
		safefile.Read(filepath.Join(dir, "cards.json"), &s.cards))
}

// send clears the sales that were waiting for the line to come back.
func send(ctx context.Context, client *pos.Client) error {
	done, err := client.SendSaved(ctx)
	for _, d := range done {
		fmt.Println(d.ID, "was", d.State+", now", d.Result.Status, d.Result.Code)
	}
	return err
}

func list(store *pos.Store) error {
	for _, e := range store.List() {
		fmt.Printf("%s %s $%d.%02d card ...%s since %s %s\n",
			e.ID, e.State, e.Cents/100, e.Cents%100, e.Last4, e.Since.Format(time.DateTime), e.Code)
	}
	return nil
}

func report(id string, result pos.Result, err error) error {
	if err == nil {
		fmt.Println(strings.TrimSpace(fmt.Sprintln(id, result.Status, result.Code, result.Reason)))
	}
	return err
}

// httpClient allows a sale 10 seconds. A payment processor that can't be reached,
// or has hung before the line is set up, is given up on after 3.
func httpClient(roots *x509.CertPool, own []tls.Certificate) *http.Client {
	const setup = 3 * time.Second
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: setup}).DialContext,
			TLSHandshakeTimeout: setup,
			TLSClientConfig:     &tls.Config{RootCAs: roots, Certificates: own, MinVersion: tls.VersionTLS13},
		},
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func loadCA(file string) (*x509.CertPool, error) {
	ca, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("no certificate found in %s", file)
	}
	return roots, nil
}

// parseDollars reads "20" or "20.00" without going through floating point.
func parseDollars(s string) (int64, error) {
	dollars, cents, hasCents := strings.Cut(s, ".")
	if !hasCents {
		cents = "00"
	}
	total, err := strconv.ParseUint(dollars+cents, 10, 63)
	if err != nil || dollars == "" || len(cents) != 2 {
		return 0, fmt.Errorf("amount %q should look like 20.00", s)
	}
	return int64(total), nil
}
