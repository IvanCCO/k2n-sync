package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

//go:embed panel.html
var page string

type command struct{ action, folder string }
type panel struct {
	status   atomic.Value
	commands chan command
}

func (p *panel) handler(host, path string) http.Handler {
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
			case p.commands <- command{action, r.PostForm.Get("folder")}:
				w.WriteHeader(202)
			default:
				w.WriteHeader(409)
			}
		default:
			w.WriteHeader(403)
		}
	})
}

func (p *panel) start(out io.Writer, open func(string)) (*http.Server, error) {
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

func (a *agent) watch(ctx context.Context, ui bool, out io.Writer, open func(string)) error {
	p := panel{commands: make(chan command, 1)}
	p.status.Store("Looking for your Kindle…")
	if ui {
		srv, err := p.start(out, open)
		if err != nil {
			return err
		}
		defer srv.Close()
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	previous := ""
	retry := a.backoff
	var rejectedFile os.FileInfo
	for {
		var cmd command
		select {
		case <-ctx.Done():
			return ctx.Err()
		case cmd = <-p.commands:
		case <-timer.C:
		}
		delay := 5 * time.Second
		var text string
		var err error
		if cmd.action == "update" {
			p.status.Store("Checking for updates…")
			text, err = a.update(ctx)
			delay = 30 * time.Second
		} else {
			if cmd.action == "folder" {
				err = a.choose(cmd.folder)
			}
			if cmd.action == "" && rejectedFile != nil {
				_, info, _ := locate(a.state.Folder, a.scan)
				if same(rejectedFile, info) {
					timer.Reset(delay)
					continue
				}
			}
			if err == nil {
				rejectedFile = nil
				if cmd.action != "" {
					p.status.Store("Checking your highlights…")
				}
				text, err = a.send(ctx, cmd.action == "")
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == errAuth {
			return err
		}
		if err != nil {
			text = err.Error()
		}
		if err != errOffline {
			retry = a.backoff
		}
		switch e := err.(type) {
		case rateLimit:
			delay = time.Duration(e)
		case rejected:
			_, rejectedFile, _ = locate(a.state.Folder, a.scan)
		default:
			switch err {
			case errOffline:
				delay = jitter(retry)
				retry = min(2*retry, 5*time.Minute)
			case errPlan:
				text += " • " + a.account
				delay = time.Hour
			case errUpdate:
				delay = time.Hour
			case errMismatch:
				delay = time.Second
			}
		}
		p.status.Store(text)
		if previous != text {
			fmt.Fprintln(out, text)
			previous = text
		}
		timer.Reset(delay)
	}
}
