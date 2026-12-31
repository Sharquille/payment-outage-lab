// Command bank runs the pretend bank.
package main

import (
	"crypto/tls"
	"flag"
	"log/slog"
	"math"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"payment-outage-lab/bank"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/safefile"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:5001", "address to listen on")
	file := flag.String("settings", "certs/bank.json", "accounts and keys")
	cert := flag.String("cert", "", "certificate, to encrypt the line from the payment company")
	key := flag.String("key", "", "the certificate's private key")
	lose := flag.Int64("lose-replies", 0, "process this many sales without answering, to imitate a broken line")
	limit := flag.Float64("sale-limit", 0, "the most that one sale may be, in dollars; 0 is no limit")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("part", "bank")

	var settings bank.Settings
	for err := safefile.Read(*file, &settings); err != nil; err = safefile.Read(*file, &settings) {
		// EVE-NG delivers the file just after the machine starts.
		log.Warn("waiting for accounts and keys", "error", err.Error())
		time.Sleep(time.Second)
	}
	server := &bank.Server{Log: log, PINKey: settings.PINKey, Ledger: bank.NewLedger(settings.Accounts)}
	server.Ledger.SaleLimit = int64(math.Round(*limit * 100))
	server.LoseReplies.Store(*lose)
	loseNext := make(chan os.Signal, 1)
	signal.Notify(loseNext, syscall.SIGUSR1) // the drills lose one reply this way
	go func() {
		for range loseNext {
			server.LoseReplies.Store(1)
		}
	}()

	check, err := pinlock.CheckValue(settings.PINKey)
	var l net.Listener
	if err == nil {
		l, err = net.Listen("tcp", *addr)
	}
	if err == nil && *cert != "" {
		var pair tls.Certificate
		pair, err = tls.LoadX509KeyPair(*cert, *key)
		l = tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
	}
	if err == nil {
		log.Info("listening", "addr", l.Addr().String(), "encrypted", *cert != "", "pin_key_check", check)
		err = server.Serve(l)
	}
	if err != nil {
		log.Error("stopped", "error", err.Error())
		os.Exit(1)
	}
}
