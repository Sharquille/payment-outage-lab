// Command bank runs the pretend bank.
package main

import (
	"flag"
	"log/slog"
	"net"
	"os"
	"time"

	"payment-outage-lab/bank"
	"payment-outage-lab/safefile"
)

func main() {
	addr := flag.String("addr", ":5001", "address to listen on")
	file := flag.String("settings", "certs/bank.json", "accounts and keys")
	lose := flag.Int64("lose-replies", 0, "process this many sales without answering, to imitate a broken line")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("part", "bank")

	var settings bank.Settings
	for err := safefile.Read(*file, &settings); err != nil; err = safefile.Read(*file, &settings) {
		// EVE-NG delivers the file just after the machine starts.
		log.Warn("waiting for accounts and keys", "error", err.Error())
		time.Sleep(time.Second)
	}
	server := &bank.Server{Log: log, PINKey: settings.PINKey, Ledger: bank.NewLedger(settings.Accounts)}
	server.LoseReplies.Store(*lose)

	l, err := net.Listen("tcp", *addr)
	if err == nil {
		log.Info("listening", "addr", l.Addr().String())
		err = server.Serve(l)
	}
	if err != nil {
		log.Error("stopped", "error", err.Error())
		os.Exit(1)
	}
}
