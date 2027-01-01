// Command gateway runs the payment processor.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	connection "github.com/moov-io/iso8583-connection"

	"payment-outage-lab/gateway"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/safefile"
)

// How the money of a credit card is asked for.
const (
	oneMessage  = "one-message"
	twoMessages = "two-messages"
)

// What happens to the proof that an online customer confirmed the order.
const (
	passOn = "pass-on"
	keep   = "keep"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8443", "address to listen on")
	bankAddr := flag.String("bank", "127.0.0.1:5001", "address of the bank")
	cert := flag.String("cert", "certs/gateway.pem", "HTTPS certificate")
	key := flag.String("key", "certs/gateway-key.pem", "HTTPS private key")
	keysFile := flag.String("keys", "certs/gateway.json", "PIN keys and the key that opens offline sales")
	bankCA := flag.String("bank-ca", "", "encrypt the line to the bank, and check its certificate with this file")
	storeCA := flag.String("store-ca", "", "only accept checkouts with a certificate signed by this file")
	used := flag.String("used", "", "remember used sale IDs in this file, also after a restart")
	acquirer := flag.String("acquirer", "", "this payment processor's number, if it uses a switch")
	shopKind := flag.String("merchant-category", gateway.Groceries, "the shop's merchant category code")
	member := flag.String("sign-on", "", "this payment processor's number at the bank, if the bank wants it to sign on")
	checkEvery := flag.Duration("echo-test-every", 5*time.Second, "ask the bank \"are you there?\" when the line is silent for this long")
	credit := flag.String("credit-cards", oneMessage, oneMessage+": the bank takes the money at once; "+twoMessages+": it is held, and collected later")
	proof := flag.String("customer-proof", passOn, "the proof that an online customer confirmed the order: "+passOn+" to the bank, or "+keep+" it in our books")
	collectEvery := flag.Duration("capture-every", 24*time.Hour, "how often to collect money that the bank holds")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("part", "gateway")

	var keys gateway.Keys
	pair, err := tls.LoadX509KeyPair(*cert, *key)
	err = errors.Join(err, safefile.Read(*keysFile, &keys))
	for err != nil {
		// EVE-NG delivers these files just after the machine starts.
		log.Warn("waiting for certificate and keys", "error", err.Error())
		time.Sleep(time.Second)
		pair, err = tls.LoadX509KeyPair(*cert, *key)
		err = errors.Join(err, safefile.Read(*keysFile, &keys))
	}
	fail := func(err error) {
		log.Error("stopped", "error", err.Error())
		os.Exit(1)
	}
	if *credit != oneMessage && *credit != twoMessages {
		fail(errors.New("credit-cards must be " + oneMessage + " or " + twoMessages))
	}
	if *proof != passOn && *proof != keep {
		fail(errors.New("customer-proof must be " + passOn + " or " + keep))
	}
	if *checkEvery <= 0 || *collectEvery <= 0 {
		fail(errors.New("a time must be more than zero"))
	}
	check, err := pinlock.CheckValue(keys.BankPIN)
	if err != nil {
		fail(err)
	}
	secure := &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}
	if *storeCA != "" {
		if secure.ClientCAs, err = loadCA(*storeCA); err != nil {
			fail(err)
		}
		secure.ClientAuth = tls.RequireAndVerifyClientCert
	}
	var options []connection.Option
	if *bankCA != "" {
		roots, err := loadCA(*bankCA)
		if err != nil {
			fail(err)
		}
		options = append(options, connection.SetTLSConfig(func(c *tls.Config) {
			c.RootCAs, c.MinVersion = roots, tls.VersionTLS13
		}))
	}
	line := gateway.OpenBankLine(*bankAddr, gateway.Timing{
		Answer: 4 * time.Second, Check: 2 * time.Second, Idle: *checkEvery, Retry: time.Second, Member: *member,
	}, log, options...)
	company, err := gateway.New(keys, line, log)
	if err != nil {
		fail(err)
	}
	if *used != "" {
		if err := company.Remember(*used); err != nil {
			fail(err)
		}
	}
	company.Acquirer, company.ShopKind = *acquirer, *shopKind
	if *member != "" {
		company.Acquirer = *member
	}
	company.KeepProof = *proof == keep
	company.CheckStores = *storeCA != ""
	if company.TwoMessages = *credit == twoMessages; company.TwoMessages {
		go company.Collect(*collectEvery, nil)
	}
	server := &http.Server{
		TLSConfig:         secure,
		Addr:              *addr,
		Handler:           company.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("listening", "addr", *addr, "bank", *bankAddr, "bank_encrypted", *bankCA != "", "checks_stores", *storeCA != "", "pin_key_check", check)
	fail(server.ListenAndServeTLS("", ""))
}

func loadCA(file string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("no certificate found in " + file)
	}
	return roots, nil
}
