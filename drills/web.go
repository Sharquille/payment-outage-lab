package drills

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"payment-outage-lab/look"
)

// Handler serves the board's page. Only listen on this computer: the page
// starts and stops programs.
func (b *Board) Handler() http.Handler {
	mux := http.NewServeMux()
	pages, err := fs.Sub(web, "web")
	if err != nil {
		panic(err) // the folder is built in
	}
	mux.Handle("GET /", http.FileServerFS(pages))
	look.Add(mux)
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) { reply(w, b.state(), nil) })
	mux.HandleFunc("POST /api/start", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, b.start(r.FormValue("id")))
	})
	mux.HandleFunc("POST /api/restart", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, b.restart(r.FormValue("part")))
	})
	mux.HandleFunc("POST /api/hint", func(w http.ResponseWriter, _ *http.Request) {
		b.view.Lock()
		if b.drill != nil && b.hints < len(b.drill.hints) {
			b.hints++
		}
		b.view.Unlock()
		reply(w, nil, nil)
	})
	mux.HandleFunc("POST /api/check", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		findings, err := b.check(r.Form["answer"])
		reply(w, findings, err)
	})
	mux.HandleFunc("POST /api/answer", func(w http.ResponseWriter, r *http.Request) {
		t, err := b.answer(r.FormValue("task"), r.FormValue("answer"))
		reply(w, t, err)
	})
	mux.HandleFunc("GET /api/messages", func(w http.ResponseWriter, r *http.Request) {
		var t talk
		err := b.look(toolMessages, func(now *run) (err error) { t, err = now.messages(r.Context()); return err })
		reply(w, t, err)
	})
	mux.HandleFunc("GET /api/connections", func(w http.ResponseWriter, r *http.Request) {
		var list []connection
		err := b.look(toolConnections, func(now *run) (err error) { list, err = now.connections(r.Context()); return err })
		reply(w, list, err)
	})
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, _ *http.Request) {
		var list []copied
		err := b.look(toolFiles, func(now *run) (err error) { list, err = now.compare(scenes[b.drill.id].Files); return err })
		reply(w, list, err)
	})
	mux.HandleFunc("POST /api/files", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, b.approve(r.FormValue("name")))
	})
	mux.HandleFunc("GET /api/logs", func(w http.ResponseWriter, _ *http.Request) {
		var list []logLine
		err := b.look(toolLogs, func(now *run) (err error) { list, err = now.logLines(); return err })
		reply(w, list, err)
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, _ *http.Request) {
		parts, err := b.settings()
		reply(w, parts, err)
	})
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		reply(w, nil, b.save(r.FormValue("part"), r.Form["name"], r.Form["value"]))
	})
	mux.HandleFunc("POST /api/wireshark", func(w http.ResponseWriter, r *http.Request) {
		saved, err := b.openWireshark(r, r.FormValue("at"), r.FormValue("keys") == "yes")
		reply(w, saved, err)
	})
	mux.HandleFunc("POST /api/terminal", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, b.openTerminal())
	})
	mux.HandleFunc("POST /api/urgent", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, b.call(r.FormValue("level")))
	})
	write := func(into func(done *record, text, complaint string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			text := strings.TrimSpace(r.FormValue("text"))
			if len(text) > maxUpdate {
				reply(w, nil, fmt.Errorf("keep it under %d characters", maxUpdate))
				return
			}
			reply(w, nil, b.keep(func(done *record, complaint string) { into(done, text, complaint) }))
		}
	}
	mux.HandleFunc("POST /api/update", write(func(done *record, text, complaint string) { done.Update, done.UpdateOn = text, complaint }))
	mux.HandleFunc("POST /api/change", write(func(done *record, text, complaint string) { done.Change, done.ChangeOn = text, complaint }))
	mux.HandleFunc("POST /api/alarm", func(w http.ResponseWriter, r *http.Request) {
		s, err := b.tryAlarm(r, r.FormValue("filter"))
		reply(w, s, err)
	})
	mux.HandleFunc("GET /case-file.md", b.caseFile)
	mux.HandleFunc("GET /packets", b.download)
	mux.HandleFunc("GET /card-messages.lua", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", "attachment")
		http.ServeFile(w, r, filepath.Join(b.root, "packets", "card-messages.lua"))
	})
	// Without these two, any website open in the same browser could use the board.
	own := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host, _, _ := net.SplitHostPort(r.Host); host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "open this page at 127.0.0.1", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/api/state" { // an open page asks for that by itself
			b.unused.Reset(idleLimit)
		}
		// The card terminal and the switch report are pages of other programs of the lab.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-src "+b.lab.till("/")+" "+b.lab.report()+"; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		own.ServeHTTP(w, r)
	})
}

func (b *Board) download(w http.ResponseWriter, r *http.Request) {
	var packets *os.File
	name := ""
	err := b.change("Saving packets", func() error {
		if b.drill == nil {
			return errors.New("start a lesson or case first")
		}
		file, err := b.lab.recording(r.Context(), r.FormValue("at"), r.FormValue("keys") == "yes")
		if err != nil {
			return err
		}
		name = b.fileName(file, r.FormValue("at"))
		packets, err = os.Open(file)
		return err
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	// The lab is free again by now: a browser can pause a download for hours.
	defer packets.Close()
	w.Header().Set("Content-Type", "application/vnd.tcpdump.pcap")
	// scripts/wireshark.sh finds the newest download by this name.
	w.Header().Set("Content-Disposition", `attachment; filename="payment-lab-`+name+`"`)
	http.ServeContent(w, r, "", time.Time{}, packets)
}

func reply(w http.ResponseWriter, body any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}
