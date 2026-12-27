// Command drills opens a page of broken payment systems to repair. Run it with
// scripts/drills.sh, from the project folder.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"payment-outage-lab/drills"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "drills:", err)
		os.Exit(1)
	}
}

func run() error {
	machines := flag.Bool("machines", false, "run every part on its own machine, reached with ssh. In EVE-NG, or with -container in Docker")
	container := flag.Bool("container", false, "let a browser outside this container open the pages")
	flag.Parse()
	// A closed terminal window sends SIGHUP.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	place, addresses := drills.Here(*container), []string{"127.0.0.1"}
	if *container {
		addresses = []string{"0.0.0.0"}
	}
	if *machines {
		place = drills.Machines(*container)
	}
	if *machines && *container {
		var err error
		if addresses, err = drills.Outside(); err != nil {
			return err
		}
	}
	var listeners []net.Listener
	for _, address := range addresses {
		listener, err := net.Listen("tcp", net.JoinHostPort(address, "8090"))
		if err != nil {
			return fmt.Errorf("another copy of the lab may be open: %w", err)
		}
		listeners = append(listeners, listener)
	}
	board, err := drills.New(".", drills.Ports{
		Till: 8080, Company: 8443, Bank: 5001, Stranger: 5002, Settings: 8445, OldSettings: 8444,
		Switch: 5010, Harbour: 5003, Report: 8092,
	}, place)
	if err != nil {
		return err
	}
	defer func() {
		stop() // it may still be waiting for the machines
		board.Close()
	}()
	if err := board.Ready(ctx); err != nil {
		return err
	}
	server := &http.Server{Handler: board.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	defer context.AfterFunc(ctx, func() { server.Close() })()
	fmt.Println("Drills: http://127.0.0.1:8090")
	fmt.Println("Press Ctrl-C to stop.")
	failed := make(chan error, len(listeners))
	for _, listener := range listeners {
		go func() { failed <- server.Serve(listener) }()
	}
	if err := <-failed; ctx.Err() == nil {
		return err
	}
	return nil
}
