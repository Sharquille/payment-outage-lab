// Command gateway runs the payment company.
package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"payment-outage-lab/gateway"
	"payment-outage-lab/safefile"
)

func main() {
	addr := flag.String("addr", ":8443", "address to listen on")
	bankAddr := flag.String("bank", "127.0.0.1:5001", "address of the bank")
	cert := flag.String("cert", "certs/gateway.pem", "HTTPS certificate")
	key := flag.String("key", "certs/gateway-key.pem", "HTTPS private key")
	keysFile := flag.String("keys", "certs/gateway.json", "PIN keys and the key that opens saved sales")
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
	line := gateway.OpenBankLine(*bankAddr, gateway.Timing{
		Answer: 4 * time.Second, Check: 2 * time.Second, Idle: 5 * time.Second, Retry: time.Second,
	}, log)
	company, err := gateway.New(keys, line, log)
	if err != nil {
		log.Error("stopped", "error", err.Error())
		os.Exit(1)
	}
	server := &http.Server{
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13},
		Addr:              *addr,
		Handler:           company.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("listening", "addr", *addr, "bank", *bankAddr)
	log.Error("stopped", "error", server.ListenAndServeTLS("", "").Error())
	os.Exit(1)
}
