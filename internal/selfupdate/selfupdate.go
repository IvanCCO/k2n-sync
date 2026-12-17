// Package selfupdate replaces the running executable with a verified build
// and keeps the previous one next to it for rollback.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
)

var (
	ErrInstall  = errors.New("update failed, the previous version was kept")
	ErrRollback = errors.New("restore the executable from the .previous file")
	ErrChecksum = errors.New("wrong size or SHA-256")
)

// Downloader fetches a build.
type Downloader interface {
	Download(ctx context.Context, url string, w io.Writer) error
}

// Newer reports whether candidate is a later stable X.Y.Z version than
// current. Older versions are never installed.
func Newer(candidate, current string) (bool, error) {
	a, b := strings.Split(candidate, "."), strings.Split(current, ".")
	if len(a) != 3 || len(b) != 3 {
		return false, deviceapi.ErrResponse
	}
	diff := 0
	for i := range a {
		x, err := strconv.ParseUint(a[i], 10, 31)
		y, other := strconv.ParseUint(b[i], 10, 31)
		if err != nil || other != nil {
			return false, deviceapi.ErrResponse
		}
		if diff == 0 {
			diff = int(x) - int(y)
		}
	}
	return diff > 0, nil
}

// CheckBinary runs "path version" and reports whether it prints v.
func CheckBinary(ctx context.Context, path, v string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, path, "version").Output()
	return err == nil && strings.TrimSpace(string(data)) == v
}

// Install downloads r, checks its size and SHA-256, runs check on it and
// swaps it in for the executable at path, keeping path+".previous". If the
// new executable fails check after the swap, the previous one is restored.
func Install(ctx context.Context, d Downloader, r deviceapi.Release, path string, check func(context.Context, string, string) bool) error {
	if r.Bytes <= 0 || r.Bytes > 64<<20 || len(r.SHA256) != 64 {
		return ErrChecksum
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".k2n-sync-*.exe")
	if err != nil {
		return ErrInstall
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	err = d.Download(ctx, r.URL, io.MultiWriter(f, h))
	if err != nil {
		f.Close()
		return err
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil || size != r.Bytes || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		f.Close()
		return ErrChecksum
	}
	if f.Chmod(0755) != nil || f.Sync() != nil {
		f.Close()
		return ErrInstall
	}
	if f.Close() != nil || !check(ctx, f.Name(), r.Version) {
		return ErrInstall
	}

	backup := path + ".previous"
	// On Unix the hard link keeps the old binary until the atomic rename.
	if runtime.GOOS == "windows" {
		if os.Rename(path, backup) != nil {
			return ErrInstall
		}
	} else {
		link := f.Name() + ".old"
		if os.Link(path, link) != nil {
			return ErrInstall
		}
		defer os.Remove(link)
		if os.Rename(link, backup) != nil {
			return ErrInstall
		}
	}
	if os.Rename(f.Name(), path) == nil && check(ctx, path, r.Version) {
		return nil
	}
	if os.Rename(backup, path) != nil {
		return ErrRollback
	}
	return ErrInstall
}
