// Command pos is a simple checkout built on the pos SDK.
//
//	pos pay -card approve -pin 1234 -amount 20.00
//	pos shop -every 5s
//	pos cancel -id <sale ID>
//	pos send
//	pos list
package main

import (
	"context"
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
	keys  pos.Keys
	cards []chip.Card
}

func run(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"pay", "shop", "cancel", "send", "list"}, args[0]) {
		return errors.New("use: pos pay | shop | cancel | send | list (add -h for options)")
	}
	command := args[0]
	flags := flag.NewFlagSet("pos "+command, flag.ExitOnError)
	gatewayURL := flags.String("gateway", "https://localhost:8443", "payment company address")
	certs := flags.String("certs", "certs", "folder made by labcert")
	data := flags.String("data", "data", "folder for saved sales and the cards' memory")
	terminal := flags.String("terminal", "STORE001", "this checkout's ID")
	id := flags.String("id", "", "sale ID (pay makes a new one if empty)")
	cardName := flags.String("card", "approve", "test card: approve, bankpin or decline (shop takes a list, and uses them in turn)")
	pin := flags.String("pin", "1234", "PIN the customer types")
	amount := flags.String("amount", "20.00", "amount in dollars")
	every := flags.Duration("every", 5*time.Second, "pause between sales (shop only)")
	perSale := flags.String("offline-sale-limit", "50.00", "largest sale allowed offline, in dollars")
	waiting := flags.String("offline-total-limit", "200.00", "most money that may wait to be sent, in dollars")
	flags.Parse(args[1:])
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cents, err1 := parseDollars(*amount)
	perSaleCents, err2 := parseDollars(*perSale)
	waitingCents, err3 := parseDollars(*waiting)
	if err := errors.Join(err1, err2, err3); err != nil {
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
	for err != nil && command == "shop" && ctx.Err() == nil {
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
	client := &pos.Client{
		GatewayURL: *gatewayURL,
		GatewayKey: gatewayKey,
		Terminal:   *terminal,
		HTTP:       httpClient(s.roots),
		Pad:        pad,
		Store:      store,
		Limits:     pos.Limits{PerSale: perSaleCents, Waiting: waitingCents},
		Log:        slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("part", "checkout"),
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
	}

	var cards []*chip.Chip
	for name := range strings.SplitSeq(*cardName, ",") {
		i := slices.IndexFunc(s.cards, func(c chip.Card) bool { return c.Name == name })
		if i < 0 {
			return fmt.Errorf("unknown test card %q", name)
		}
		card, err := chip.Insert(s.cards[i], filepath.Join(*data, "card-"+name+".json"))
		if err != nil {
			return err
		}
		cards = append(cards, card)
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

func load(dir, terminal string) (s secrets, err error) {
	s.roots, err = loadCA(filepath.Join(dir, "ca.pem"))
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

// httpClient allows a sale 10 seconds. A payment company that can't be reached,
// or has hung before the line is set up, is given up on after 3.
func httpClient(roots *x509.CertPool) *http.Client {
	const setup = 3 * time.Second
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: setup}).DialContext,
			TLSHandshakeTimeout: setup,
			TLSClientConfig:     &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13},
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
