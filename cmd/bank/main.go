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
	cert := flag.String("cert", "", "certificate, to encrypt the line from the payment processor")
	key := flag.String("key", "", "the certificate's private key")
	lose := flag.Int64("lose-replies", 0, "process this many sales without answering, to imitate a broken line")
	limit := flag.Float64("sale-limit", 0, "the most that one sale may be, in dollars; 0 is no limit")
	tapLimit := flag.Float64("tap-limit", 0, "the most that a card may pay with a tap and no PIN, in dollars; 0 is no limit")
	onlineLimit := flag.Float64("online-limit", 0, "the most that an online order may be without the customer's confirmation, in dollars; 0 is no limit")
	hangUp := flag.Duration("hang-up-after", 30*time.Second, "close a line that is silent for this long")
	member := flag.String("sign-on", "", "the only institution ID that may sign on; without it, nobody has to")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("part", "bank")

	var settings bank.Settings
	for err := safefile.Read(*file, &settings); err != nil; err = safefile.Read(*file, &settings) {
		// EVE-NG delivers the file just after the machine starts.
		log.Warn("waiting for accounts and keys", "error", err.Error())
		time.Sleep(time.Second)
	}
	server := &bank.Server{Log: log, PINKey: settings.PINKey, Ledger: bank.NewLedger(settings.Accounts), HangUpAfter: *hangUp, Member: *member}
	cents := func(dollars float64) int64 { return int64(math.Round(dollars * 100)) }
	server.Ledger.SaleLimit, server.Ledger.TapLimit, server.Ledger.OnlineLimit = cents(*limit), cents(*tapLimit), cents(*onlineLimit)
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
