// Package panel serves the local status page. It listens on 127.0.0.1 with
// a random port and path, checks Host on every request and Origin on every
// action, and never sees the device token.
package panel

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

//go:embed panel.html
var page string

// Command is an action the user asked for in the panel: "send", "update",
// or "folder" with the chosen Folder ("" to detect automatically).
type Command struct{ Action, Folder string }

// Panel holds the status text and the pending command.
type Panel struct {
	status   atomic.Value
	commands chan Command
}

// New returns a panel that holds at most one pending command.
func New() *Panel { return &Panel{commands: make(chan Command, 1)} }

// SetStatus replaces the text the page shows.
func (p *Panel) SetStatus(text string) { p.status.Store(text) }

// Ask queues an action as if the user asked for it in the page. It reports
// false when another action is already waiting.
func (p *Panel) Ask(c Command) bool {
	select {
	case p.commands <- c:
		return true
	default:
		return false
	}
}

// Commands delivers the actions the user asked for.
func (p *Panel) Commands() <-chan Command { return p.commands }

func (p *Panel) handler(host, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if r.Host != host || r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.RawQuery == "status":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprint(w, p.status.Load())
		case r.Method == "GET":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, page)
		case r.Method == "POST" && r.Header.Get("Origin") == "http://"+host:
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if r.ParseForm() != nil {
				w.WriteHeader(400)
				return
			}
			action := r.PostForm.Get("action")
			if action != "send" && action != "folder" && action != "update" {
				w.WriteHeader(400)
				return
			}
			select {
			case p.commands <- Command{action, r.PostForm.Get("folder")}:
				w.WriteHeader(202)
			default:
				w.WriteHeader(409)
			}
		default:
			w.WriteHeader(403)
		}
	})
}

// Start serves the page, prints its address to out and opens it.
func (p *Panel) Start(out io.Writer, open func(string)) (*http.Server, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("could not open the local panel")
	}
	host, path := listener.Addr().String(), "/"+rand.Text()
	server := &http.Server{Handler: p.handler(host, path), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go server.Serve(listener)
	address := "http://" + host + path
	fmt.Fprintln(out, address)
	open(address)
	return server, nil
}
