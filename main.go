package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"
)

const usage = "k2n-sync [pair | send | watch | ui | update | version] [--folder PATH] [--file-token] [--no-browser] [--base-url URL]"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout, browser); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func browser(address string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

func run(ctx context.Context, args []string, out io.Writer, open func(string)) error {
	action := "ui"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	switch action {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprintln(out, usage)
		return nil
	case "send", "watch", "pair", "ui", "update":
	default:
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("k2n-sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	site := fs.String("base-url", defaultSite, "")
	folder := fs.String("folder", "", "")
	file := fs.Bool("file-token", false, "")
	headless := fs.Bool("no-browser", false, "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return errors.New(usage)
	}
	if *headless {
		open = func(string) {}
	}
	c, err := newClient(*site)
	if err != nil {
		return err
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return errConfig
	}
	state, err := load(filepath.Join(dir, "k2n-sync"), c.base)
	if err != nil {
		return err
	}
	a := &agent{
		api: c, state: state, scan: volumes, delay: 2 * time.Second, backoff: time.Second,
		account: c.base + "/en/export",
	}
	if action == "update" {
		if state.Paired {
			a.token, _ = state.token(ctx)
		}
		result, err := a.update(ctx)
		if err == nil {
			fmt.Fprintln(out, result)
		}
		return err
	}
	if *folder != "" {
		if err := a.choose(*folder); err != nil {
			return err
		}
	}
	for {
		if action == "pair" || !state.Paired {
			if err := a.pair(ctx, *file, func(ch challenge) {
				fmt.Fprintf(out, "Open %s and confirm the code %s\n", ch.VerifyURL, ch.UserCode)
				open(ch.VerifyURL)
			}); err != nil {
				return err
			}
			fmt.Fprintln(out, "Device linked.")
			a.checkPlan = true
			a.planAfter = time.Time{}
		} else {
			a.token, err = state.token(ctx)
			if err != nil {
				return err
			}
		}
		if action == "pair" {
			err = a.access(ctx)
		} else if action == "send" {
			var result string
			result, err = a.send(ctx, false)
			if err == nil {
				fmt.Fprintln(out, result)
			}
		} else {
			err = a.watch(ctx, action == "ui", out, open)
		}
		if err == errPlan {
			fmt.Fprintln(out, a.account)
		}
		if err != errAuth {
			return err
		}
		*file = *file || state.FileToken != ""
		if err = state.revoke(ctx); err != nil {
			return err
		}
		fmt.Fprintln(out, errAuth)
		a.token = ""
		a.last = nil
	}
}

type agent struct {
	api            service
	state          *store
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
}

func (a *agent) choose(folder string) error {
	if folder != "" && folder != "auto" {
		if !filepath.IsAbs(folder) {
			return errors.New("use the absolute path of the drive")
		}
		folder = filepath.Clean(folder)
		if _, _, err := locate(folder, nil); err != nil {
			return err
		}
	} else {
		folder = ""
	}
	next := a.state.settings
	next.Folder = folder
	a.last = nil
	return a.state.save(next)
}

func (a *agent) pair(ctx context.Context, file bool, show func(challenge)) error {
	ch, err := a.api.start(ctx)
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
		if sleep(ctx, interval) != nil {
			return errExpired
		}
		token, err := a.api.poll(ctx, ch.DeviceCode)
		if wait, ok := err.(rateLimit); ok {
			interval = max(interval+5*time.Second, time.Duration(wait))
			continue
		}
		if err == errOffline {
			interval = jitter(2 * interval)
			continue
		}
		if err == errPending {
			continue
		}
		if err != nil {
			return err
		}
		if err = a.state.authorize(ctx, token, file); err != nil {
			return err
		}
		a.token = token
		a.api.event(ctx, token, "app_started", "")
		return nil
	}
}

func jitter(delay time.Duration) time.Duration {
	return min(delay+rand.N(delay/4+1), 5*time.Minute)
}

func (a *agent) access(ctx context.Context) error {
	address, err := a.api.me(ctx, a.token)
	if address != "" {
		a.account = address
	}
	if err == nil {
		a.checkPlan = false
	}
	return err
}

func (a *agent) send(ctx context.Context, watch bool) (string, error) {
	if a.updateRequired {
		return "", errUpdate
	}
	if time.Now().Before(a.blockedUntil) {
		return "", rateLimit(time.Until(a.blockedUntil))
	}
	if watch && a.checkPlan && time.Now().Before(a.planAfter) {
		return "", errPlan
	}
	var result string
	var err error
	attempts := 3
	if watch {
		attempts = 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err = sleep(ctx, jitter(a.backoff<<(attempt-1))); err != nil {
				return "", err
			}
		}
		result, err = a.syncOnce(ctx, watch)
		if err != errOffline && err != errMismatch {
			break
		}
	}
	if err == nil || ctx.Err() != nil || err == errAuth || err == errMissing || err == errMultiple {
		return result, err
	}
	if limit, ok := err.(rateLimit); ok {
		a.blockedUntil = time.Now().Add(time.Duration(limit))
		return "", err
	}
	if err == errUpdate {
		a.updateRequired = true
	}
	if err == errPlan {
		a.checkPlan = true
		a.planAfter = time.Now().Add(time.Hour)
	}
	code := map[error]string{
		errRead: "read_failed", errPlan: "plan_required", errOffline: "unavailable",
		errWriting: "changing", errConfig: "storage", errUpdate: "update_required", errMismatch: "sha256_mismatch",
	}[err]
	if invalid, ok := err.(rejected); ok {
		code = string(invalid)
	}
	if code == "" {
		code = "unexpected"
	}
	a.api.event(ctx, a.token, "sync_failed", code)
	return "", err
}

func (a *agent) syncOnce(ctx context.Context, watch bool) (string, error) {
	if a.checkPlan {
		if err := a.access(ctx); err != nil {
			return "", err
		}
	}
	root, info, err := locate(a.state.Folder, a.scan)
	if err != nil {
		a.last = nil
		return "", err
	}
	const unchanged = "Highlights are up to date."
	if watch && a.last != nil && time.Since(a.lastRead) < time.Minute && same(a.last, info) {
		return unchanged, nil
	}
	s, err := readStable(ctx, root, info, a.delay)
	if err != nil {
		return "", err
	}
	defer s.Close()
	a.last = nil
	a.lastRead = time.Now()
	if s.digest == a.state.Digest {
		a.last = s.info
		return unchanged, nil
	}
	err = a.api.upload(ctx, a.token, s)
	remoteCopy := err == alreadyImported
	if err != nil && !remoteCopy {
		return "", err
	}
	next := a.state.settings
	next.Digest = s.digest
	if err = a.state.save(next); err != nil {
		return "", err
	}
	a.last = s.info
	if remoteCopy {
		a.api.event(ctx, a.token, "sync_unchanged", "")
		return unchanged, nil
	}
	a.api.event(ctx, a.token, "sync_succeeded", "")
	return "Highlights sent.", nil
}
