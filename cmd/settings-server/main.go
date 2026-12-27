// Command settings-server hands each checkout its settings. The files are
// signed when they are made, so this server can pass them on but not change
// them.
package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"payment-outage-lab/pos"
)

const closedFor = 2500 * time.Millisecond // how long a reload takes

var terminalFormat = regexp.MustCompile(`^[A-Z0-9]{8}$`)

func main() {
	addr := flag.String("addr", "127.0.0.1:8445", "address to listen on")
	cert := flag.String("cert", "certs/settings.pem", "HTTPS certificate")
	key := flag.String("key", "certs/settings-key.pem", "HTTPS private key")
	folder := flag.String("folder", "certs/terminal-settings", "one settings file and signature for each checkout")
	every := flag.Duration("reload-every", 24*time.Hour, "how often to read the certificate again; the port is closed meanwhile")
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

	for {
		err := serve(*addr, *cert, *key, mux, *every, log)
		if err != nil {
			log.Error("stopped", "error", err.Error())
			os.Exit(1)
		}
		log.Info("reloading, port closed")
		time.Sleep(closedFor)
	}
}

// serve answers until it is time to reload.
func serve(addr, cert, key string, handler http.Handler, reload time.Duration, log *slog.Logger) error {
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Second,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13},
		ErrorLog:  slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("listening", "addr", addr, "reload_every", reload.String())
	time.AfterFunc(reload, func() { server.Close() })
	if err := server.ServeTLS(listener, "", ""); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
