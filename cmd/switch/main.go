// Command switch runs the card switch and its report page.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/cardswitch"
	"payment-outage-lab/gateway"
	"payment-outage-lab/safefile"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("part", "switch")
	if err := run(log); err != nil {
		log.Error("stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := flag.String("addr", "127.0.0.1:5010", "address to listen on")
	report := flag.String("report", "127.0.0.1:8092", "address of the report page")
	acquirer := flag.String("our-acquirer", "400001", "our payment processor's number")
	keys := flag.String("keys", "certs/switch.json", "PIN keys")
	routes := flag.String("routes", "settings/routes.csv", "which first digits belong to which bank")
	ours := flag.String("our-bank", "127.0.0.1:5001", "address of our bank")
	harbour := flag.String("harbour-bank", "127.0.0.1:5003", "address of Harbour Bank")
	harbourCA := flag.String("harbour-ca", "", "encrypt the line to Harbour Bank, and check its certificate with this file")
	flag.Parse()

	var options []connection.Option
	if *harbourCA != "" {
		pem, err := os.ReadFile(*harbourCA)
		if err != nil {
			return err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return errors.New("no certificate found in " + *harbourCA)
		}
		options = append(options, connection.SetTLSConfig(func(c *tls.Config) { c.RootCAs, c.MinVersion = roots, tls.VersionTLS13 }))
	}
	banks := map[string]*gateway.BankLine{
		cardswitch.OurBank:     gateway.OpenBankLine(*ours, cardswitch.Timing, log.With("to", cardswitch.OurBank)),
		cardswitch.HarbourBank: gateway.OpenBankLine(*harbour, cardswitch.Timing, log.With("to", cardswitch.HarbourBank), options...),
	}
	table, err := cardswitch.ReadRoutes(*routes, banks)
	if err != nil {
		return err
	}
	s := cardswitch.New(*acquirer, table, banks, log)
	if err := safefile.Read(*keys, &s.Keys); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	log.Info("listening", "addr", *addr, "report", *report, "routes", len(table), "harbour_encrypted", *harbourCA != "")
	failed := make(chan error, 2)
	go func() { failed <- s.Serve(listener) }()
	page := &http.Server{Addr: *report, Handler: s.Report(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	go func() { failed <- page.ListenAndServe() }()
	return <-failed
}
