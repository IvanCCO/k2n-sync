// Package agent links the computer to an account and keeps the Kindle's
// highlights uploaded: once, on a loop, or from the local panel.
package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/kindle"
	"github.com/IvanCCO/k2n-sync/internal/panel"
	"github.com/IvanCCO/k2n-sync/internal/state"
	"github.com/IvanCCO/k2n-sync/internal/wait"
)

// API is the part of the device API the agent uses.
type API interface {
	Start(ctx context.Context) (deviceapi.Challenge, error)
	Poll(ctx context.Context, deviceCode string) (string, error)
	Me(ctx context.Context, token string) (string, error)
	Upload(ctx context.Context, token string, src deviceapi.Source) (string, error)
	Deliver(ctx context.Context, token, importID, digest string, cursor deviceapi.Delivery) (deviceapi.Delivery, error)
	Event(ctx context.Context, token, kind, code string)
	Latest(ctx context.Context) (deviceapi.Release, error)
	Download(ctx context.Context, url string, w io.Writer) error
}

// Mode is what Run does once the device is linked.
type Mode int

const (
	// Pair links the device again and checks the account.
	Pair Mode = iota
	// Send checks the file once and waits for the server.
	Send
	// Watch keeps checking the file.
	Watch
	// UI keeps checking the file, serves the local panel and opens it.
	UI
	// Background is UI without opening the panel, for start at login. It
	// never links the device: that needs the user.
	Background
)

// ErrNotLinked is returned in Background mode when the device is not linked.
var ErrNotLinked = errors.New("this computer is not linked yet: open K2N Sync to link it")

// Agent keeps the state between checks.
type Agent struct {
	// Notify shows a desktop notification. Nil means none.
	Notify func(title, body string)
	// OnStatus receives every status line the panel shows. Nil means none.
	OnStatus func(text string)
	// OnPanel receives the address of the local panel once it serves.
	OnPanel func(address string)
	// OnLinked runs after the device is linked.
	OnLinked func()

	api            API
	state          *state.Store
	token          string
	scan           func() []string
	delay, backoff time.Duration
	last           os.FileInfo
	checkPlan      bool
	updateRequired bool
	account        string
	planAfter      time.Time
	lastRead       time.Time
	blockedUntil   time.Time
	checkedIn      time.Time
	poll           time.Duration
	show           func(text string)
	// announced is the SHA-256 whose sync was already announced.
	announced string
	hold      hold
	panel     atomic.Pointer[panel.Panel]
}

// New returns an agent that scans the usual mount points. account is the
// page shown when the plan is inactive.
func New(api API, st *state.Store, account string) *Agent {
	return &Agent{api: api, state: st, scan: kindle.Volumes, delay: 2 * time.Second, backoff: time.Second, poll: 5 * time.Second, account: account}
}

// ChooseFolder saves the drive folder to use, or detection when folder is
// "" or "auto".
func (a *Agent) ChooseFolder(folder string) error {
	if folder != "" && folder != "auto" {
		if !filepath.IsAbs(folder) {
			return errors.New("use the absolute path of the drive")
		}
		folder = filepath.Clean(folder)
		if _, _, err := kindle.Locate(folder, nil); err != nil {
			return err
		}
	} else {
		folder = ""
	}
	next := a.state.Settings
	next.Folder = folder
	a.last = nil
	return a.state.Save(next)
}

// Run links the device when needed and then does mode. When the server
// revokes the token, it links again. fileToken keeps a new token in the
// state file instead of the keychain. open shows a URL to the user.
func (a *Agent) Run(ctx context.Context, mode Mode, fileToken bool, out io.Writer, open func(string)) error {
	for {
		if mode == Background && !a.state.Paired {
			return ErrNotLinked
		}
		if mode == Pair || !a.state.Paired {
			if err := a.pair(ctx, fileToken, func(ch deviceapi.Challenge) {
				fmt.Fprintf(out, "Open %s and confirm the code %s\n", ch.VerifyURL, ch.UserCode)
				// Opened by a double click there is no terminal: the code
				// must also show where the user can compare it with the site.
				text := "Confirm code " + ch.UserCode + " in your browser"
				if a.OnStatus != nil {
					a.OnStatus(text)
				}
				a.notify("Link this computer", text+". Approve only if the site shows the same code.")
				open(ch.VerifyURL)
			}); err != nil {
				return err
			}
			fmt.Fprintln(out, "Device linked.")
			a.checkPlan = true
			a.planAfter = time.Time{}
			if a.OnLinked != nil {
				a.OnLinked()
			}
		} else {
			token, err := a.state.Token(ctx)
			if err != nil {
				return err
			}
			a.token = token
		}
		var err error
		switch mode {
		case Pair:
			err = a.access(ctx)
		case Send:
			var result string
			previous := ""
			a.show = func(text string) {
				if text != previous {
					fmt.Fprintln(out, text)
					previous = text
				}
			}
			result, err = a.send(ctx, false)
			a.show = nil
			if err == nil {
				fmt.Fprintln(out, result)
			}
		default:
			err = a.watch(ctx, mode, out, open)
		}
		if errors.Is(err, deviceapi.ErrPlan) {
			fmt.Fprintln(out, a.account)
		}
		if !errors.Is(err, deviceapi.ErrAuth) {
			return err
		}
		if mode == Background {
			// Linking again needs the user; the next start asks for it.
			if err := a.state.Revoke(ctx); err != nil {
				return err
			}
			return ErrNotLinked
		}
		fileToken = fileToken || a.state.FileToken != ""
		if err = a.state.Revoke(ctx); err != nil {
			return err
		}
		fmt.Fprintln(out, deviceapi.ErrAuth)
		a.token = ""
		a.last = nil
	}
}

func (a *Agent) pair(ctx context.Context, file bool, show func(deviceapi.Challenge)) error {
	ch, err := a.api.Start(ctx)
	if err != nil {
		return err
	}
	show(ch)
	expires := ch.ExpiresIn
	if expires <= 0 || expires > 1800 {
		expires = 600
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(expires)*time.Second)
	defer cancel()
	interval := time.Duration(max(1, min(ch.Interval, 60))) * time.Second
	for {
		if wait.Sleep(ctx, interval) != nil {
			return deviceapi.ErrExpired
		}
		token, err := a.api.Poll(ctx, ch.DeviceCode)
		if limit, ok := rateLimit(err); ok {
			interval = max(interval+5*time.Second, limit)
			continue
		}
		if errors.Is(err, deviceapi.ErrOffline) {
			interval = jitter(2 * interval)
			continue
		}
		if errors.Is(err, deviceapi.ErrPending) {
			continue
		}
		if err != nil {
			return err
		}
		if err = a.state.Authorize(ctx, token, file); err != nil {
			return err
		}
		a.token = token
		a.api.Event(ctx, token, "app_started", "")
		return nil
	}
}

func jitter(delay time.Duration) time.Duration {
	return min(delay+rand.N(delay/4+1), 5*time.Minute)
}

func (a *Agent) access(ctx context.Context) error {
	a.checkedIn = time.Now()
	address, err := a.api.Me(ctx, a.token)
	if address != "" {
		a.account = address
	}
	if err == nil {
		a.checkPlan = false
	}
	return err
}

// rateLimit returns how long the server asked to wait, if it did.
func rateLimit(err error) (time.Duration, bool) {
	var limit deviceapi.RateLimitError
	if errors.As(err, &limit) {
		return time.Duration(limit), true
	}
	return 0, false
}

// rejection returns the code of an error that is final for this file.
func rejection(err error) (string, bool) {
	var r deviceapi.RejectedError
	if errors.As(err, &r) {
		return string(r), true
	}
	if errors.Is(err, kindle.ErrTooLarge) {
		return "file_too_large", true
	}
	return "", false
}

// send checks the file and uploads it if it changed. In watch mode it makes
// one attempt and honors the pauses set by earlier failures; otherwise it
// retries network failures and changed files up to three times.
func (a *Agent) send(ctx context.Context, watch bool) (string, error) {
	if a.updateRequired {
		return "", deviceapi.ErrUpdate
	}
	if time.Now().Before(a.blockedUntil) {
		return "", deviceapi.RateLimitError(time.Until(a.blockedUntil))
	}
	if watch && a.checkPlan && time.Now().Before(a.planAfter) {
		return "", deviceapi.ErrPlan
	}
	if !watch {
		// Asked by the user: try a delivery that waits on the site again.
		a.hold = hold{}
	}
	var result string
	var err error
	attempts := 3
	if watch {
		attempts = 1
	}
	for attempt := range attempts {
		if attempt > 0 {
			if err = wait.Sleep(ctx, jitter(a.backoff<<(attempt-1))); err != nil {
				return "", err
			}
		}
		result, err = a.syncOnce(ctx, watch)
		if !errors.Is(err, deviceapi.ErrOffline) && !errors.Is(err, deviceapi.ErrMismatch) {
			break
		}
	}
	if err == nil {
		var text string
		if text, err = a.deliver(ctx); text != "" {
			result = text
		}
	}
	if err == nil || ctx.Err() != nil || errors.Is(err, deviceapi.ErrAuth) || errors.Is(err, kindle.ErrMissing) || errors.Is(err, kindle.ErrMultiple) {
		return result, err
	}
	if limit, ok := rateLimit(err); ok {
		a.blockedUntil = time.Now().Add(limit)
		return "", err
	}
	if errors.Is(err, deviceapi.ErrUpdate) {
		a.updateRequired = true
	}
	if errors.Is(err, deviceapi.ErrPlan) {
		a.checkPlan = true
		a.planAfter = time.Now().Add(time.Hour)
	}
	a.api.Event(ctx, a.token, "sync_failed", failureCode(err))
	return "", err
}

// failureCode is the technical code sent with a sync_failed event.
func failureCode(err error) string {
	if code, ok := rejection(err); ok {
		return code
	}
	for _, known := range []struct {
		err  error
		code string
	}{
		{kindle.ErrRead, "read_failed"}, {deviceapi.ErrPlan, "plan_required"}, {deviceapi.ErrOffline, "unavailable"},
		{kindle.ErrWriting, "changing"}, {state.ErrConfig, "storage"}, {deviceapi.ErrUpdate, "update_required"},
		{deviceapi.ErrMismatch, "sha256_mismatch"}, {deviceapi.ErrImportGone, "import_not_found"},
	} {
		if errors.Is(err, known.err) {
			return known.code
		}
	}
	return "unexpected"
}

func (a *Agent) syncOnce(ctx context.Context, watch bool) (string, error) {
	if a.checkPlan {
		if err := a.access(ctx); err != nil {
			return "", err
		}
	}
	root, info, err := kindle.Locate(a.state.Folder, a.scan)
	if err != nil {
		a.last = nil
		return "", err
	}
	const unchanged = "Highlights are up to date."
	if watch && a.last != nil && time.Since(a.lastRead) < time.Minute && kindle.Same(a.last, info) {
		return unchanged, nil
	}
	s, err := kindle.ReadStable(ctx, root, info, a.delay)
	if err != nil {
		return "", err
	}
	defer s.Close()
	a.last = nil
	a.lastRead = time.Now()
	if s.Digest() == a.state.Digest {
		a.last = s.Info()
		return unchanged, nil
	}
	if a.announced != s.Digest() && a.state.Delivered != s.Digest() {
		a.announced = s.Digest()
		a.notify("Syncing your Kindle", "Sending your highlights to Notion…")
	}
	a.report("Sending your highlights…")
	id, err := a.api.Upload(ctx, a.token, s)
	remoteCopy := errors.Is(err, deviceapi.ErrAlreadyImported)
	if err != nil && !remoteCopy {
		return "", err
	}
	next := a.state.Settings
	next.Digest = s.Digest()
	next.ImportID = id
	if err = a.state.Save(next); err != nil {
		return "", err
	}
	a.last = s.Info()
	if remoteCopy {
		a.api.Event(ctx, a.token, "sync_unchanged", "")
		return unchanged, nil
	}
	a.api.Event(ctx, a.token, "sync_succeeded", "")
	return "Highlights sent.", nil
}
