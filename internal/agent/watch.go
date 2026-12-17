package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/kindle"
	"github.com/IvanCCO/k2n-sync/internal/panel"
)

// SendNow asks the running watch to check the Kindle and deliver now, as the
// panel's button does. It reports false when not watching or busy.
func (a *Agent) SendNow() bool {
	p := a.panel.Load()
	return p != nil && p.Ask(panel.Command{Action: "send"})
}

// watch checks the file every few seconds until ctx is done or the token is
// revoked, backing off after failures. In UI and Background modes it also
// serves the panel and runs the actions asked for there; UI opens it.
func (a *Agent) watch(ctx context.Context, mode Mode, out io.Writer, open func(string)) error {
	p := panel.New()
	a.panel.Store(p)
	defer a.panel.Store(nil)
	status := func(text string) {
		p.SetStatus(text)
		if a.OnStatus != nil {
			a.OnStatus(text)
		}
	}
	a.show = status
	defer func() { a.show = nil }()
	status("Looking for your Kindle…")
	if mode == UI || mode == Background {
		srv, err := p.Start(out, func(address string) {
			if a.OnPanel != nil {
				a.OnPanel(address)
			}
			if mode == UI {
				open(address)
			}
		})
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
		var cmd panel.Command
		select {
		case <-ctx.Done():
			return ctx.Err()
		case cmd = <-p.Commands():
		case <-timer.C:
		}
		delay := 5 * time.Second
		var text string
		var err error
		if time.Since(a.checkedIn) >= CheckInEvery {
			// Lets the site show the app as running. Failures wait for the
			// next period; the checks below handle the network.
			if err = a.access(ctx); errors.Is(err, deviceapi.ErrAuth) {
				return err
			} else if errors.Is(err, deviceapi.ErrPlan) {
				a.checkPlan = true
			}
			err = nil
		}
		if cmd.Action == "update" {
			status("Checking for updates…")
			text, err = a.update(ctx)
			delay = 30 * time.Second
		} else {
			if cmd.Action == "folder" {
				err = a.ChooseFolder(cmd.Folder)
			}
			if cmd.Action == "" && rejectedFile != nil {
				_, info, _ := kindle.Locate(a.state.Folder, a.scan)
				if kindle.Same(rejectedFile, info) {
					timer.Reset(delay)
					continue
				}
			}
			if err == nil {
				rejectedFile = nil
				if cmd.Action != "" {
					status("Checking your highlights…")
				}
				text, err = a.send(ctx, cmd.Action == "")
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, deviceapi.ErrAuth) {
			return err
		}
		if err != nil {
			text = err.Error()
		}
		if !errors.Is(err, deviceapi.ErrOffline) {
			retry = a.backoff
		}
		if limit, ok := rateLimit(err); ok {
			delay = limit
		} else if _, ok := rejection(err); ok {
			_, rejectedFile, _ = kindle.Locate(a.state.Folder, a.scan)
		} else {
			switch {
			case errors.Is(err, deviceapi.ErrOffline):
				delay = jitter(retry)
				retry = min(2*retry, 5*time.Minute)
			case errors.Is(err, deviceapi.ErrPlan):
				text += " • " + a.account
				delay = time.Hour
			case errors.Is(err, deviceapi.ErrUpdate):
				delay = time.Hour
			case errors.Is(err, deviceapi.ErrMismatch):
				delay = time.Second
			}
		}
		status(text)
		if previous != text {
			fmt.Fprintln(out, text)
			previous = text
		}
		timer.Reset(delay)
	}
}
