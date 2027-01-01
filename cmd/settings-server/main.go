// Command settings-server hands each checkout its settings. The files are
// signed when they are made, so this server can pass them on but not change
// them.
package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"payment-outage-lab/pos"
)

var terminalFormat = regexp.MustCompile(`^[A-Z0-9]{8}$`)

func main() {
	addr := flag.String("addr", "127.0.0.1:8445", "address to listen on")
	cert := flag.String("cert", "certs/settings.pem", "HTTPS certificate")
	key := flag.String("key", "certs/settings-key.pem", "HTTPS private key")
	folder := flag.String("folder", "certs/terminal-settings", "one settings file and signature for each checkout")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("part", "settings-server")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/settings/{terminal}", func(w http.ResponseWriter, r *http.Request) {
		terminal := r.PathValue("terminal")
		if !terminalFormat.MatchString(terminal) {
			http.Error(w, "bad terminal ID", http.StatusBadRequest)
			return
		}
		body, err1 := os.ReadFile(filepath.Join(*folder, terminal+".json"))
		signature, err2 := os.ReadFile(filepath.Join(*folder, terminal+".sig"))
		if err := errors.Join(err1, err2); err != nil {
			log.Warn("no settings for this checkout", "terminal", terminal, "error", err.Error())
			http.Error(w, "no settings for this checkout", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set(pos.SignatureHeader, string(signature))
		w.Write(body)
		log.Info("settings sent", "terminal", terminal, "from", r.RemoteAddr)
	})

	pair, err := tls.LoadX509KeyPair(*cert, *key)
	if err == nil {
		server := &http.Server{
			Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute,
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13},
			ErrorLog:  slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		}
		log.Info("listening", "addr", *addr)
		err = server.ListenAndServeTLS("", "")
	}
	log.Error("stopped", "error", err.Error())
	os.Exit(1)
}
