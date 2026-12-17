// Package instance keeps one copy of the app running per user. The running
// copy holds a lock file and publishes the address of its local panel; a
// second copy (a double click, a k2n-sync:// link, start at login) finds
// that address, hands the user over to it and exits.
package instance

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrRunning means another copy holds the lock.
var ErrRunning = errors.New("k2n-sync is already running")

// Lock is held by the running copy until Release.
type Lock struct {
	file *os.File
	dir  string
}

// Acquire takes the lock in dir, or returns ErrRunning.
func Acquire(dir string) (*Lock, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "instance.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := lock(f); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{file: f, dir: dir}, nil
}

func addressFile(dir string) string { return filepath.Join(dir, "instance.address") }

// Publish tells later copies where the panel is.
func (l *Lock) Publish(address string) error {
	name := addressFile(l.dir)
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, []byte(address), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// Release forgets the address and frees the lock.
func (l *Lock) Release() {
	os.Remove(addressFile(l.dir))
	l.file.Close()
}

// Address waits up to wait for the running copy to publish a panel that
// answers, and returns it.
func Address(ctx context.Context, dir string, wait time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		if address, ok := alive(ctx, dir); ok {
			return address, nil
		}
		select {
		case <-ctx.Done():
			return "", errors.New("the running k2n-sync did not answer")
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// alive reads the published address and checks that the panel answers. Only
// a loopback panel address is ever accepted.
func alive(ctx context.Context, dir string) (string, bool) {
	data, err := os.ReadFile(addressFile(dir))
	if err != nil || len(data) > 512 {
		return "", false
	}
	address := strings.TrimSpace(string(data))
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.RawQuery != "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?status", nil)
	if err != nil {
		return "", false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", false
	}
	res.Body.Close()
	return address, res.StatusCode == http.StatusOK
}
