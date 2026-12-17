package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var (
	errInstall  = errors.New("update failed, the previous version was kept")
	errRollback = errors.New("restore the executable from the .previous file")
	errChecksum = errors.New("wrong size or SHA-256")
)

// Stable releases only. Never install an older version.
func newer(candidate, current string) (bool, error) {
	a, b := strings.Split(candidate, "."), strings.Split(current, ".")
	if len(a) != 3 || len(b) != 3 {
		return false, errResponse
	}
	diff := 0
	for i := range a {
		x, err := strconv.ParseUint(a[i], 10, 31)
		y, other := strconv.ParseUint(b[i], 10, 31)
		if err != nil || other != nil {
			return false, errResponse
		}
		if diff == 0 {
			diff = int(x) - int(y)
		}
	}
	return diff > 0, nil
}

func (a *agent) update(ctx context.Context) (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", errInstall
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", errInstall
	}
	r, err := a.api.latest(ctx)
	if err != nil {
		return "", err
	}
	available, err := newer(r.Version, version)
	if err != nil {
		return "", err
	}
	if !available {
		return "Already on the latest version.", nil
	}
	if r.URL == "" {
		return "", errors.New("no build for this platform")
	}
	if err = install(ctx, a.api, r, path, checkBinary); err != nil {
		a.api.event(ctx, a.token, "update_failed", "install_failed")
		return "", err
	}
	a.api.event(ctx, a.token, "update_installed", "")
	return fmt.Sprintf("Version %s installed. Restart k2n-sync.", r.Version), nil
}

func checkBinary(ctx context.Context, path, v string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, path, "version").Output()
	return err == nil && strings.TrimSpace(string(data)) == v
}

func install(ctx context.Context, api service, r release, path string, check func(context.Context, string, string) bool) error {
	if r.Bytes <= 0 || r.Bytes > 64<<20 || len(r.SHA256) != 64 {
		return errChecksum
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".k2n-sync-*.exe")
	if err != nil {
		return errInstall
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	err = api.download(ctx, r.URL, io.MultiWriter(f, h))
	if err != nil {
		f.Close()
		return err
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil || size != r.Bytes || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		f.Close()
		return errChecksum
	}
	if f.Chmod(0755) != nil || f.Sync() != nil {
		f.Close()
		return errInstall
	}
	if f.Close() != nil || !check(ctx, f.Name(), r.Version) {
		return errInstall
	}

	backup := path + ".previous"
	// On Unix the hard link keeps the old binary until the atomic rename.
	if runtime.GOOS == "windows" {
		if os.Rename(path, backup) != nil {
			return errInstall
		}
	} else {
		link := f.Name() + ".old"
		if os.Link(path, link) != nil {
			return errInstall
		}
		defer os.Remove(link)
		if os.Rename(link, backup) != nil {
			return errInstall
		}
	}
	if os.Rename(f.Name(), path) == nil && check(ctx, path, r.Version) {
		return nil
	}
	if os.Rename(backup, path) != nil {
		return errRollback
	}
	return errInstall
}
