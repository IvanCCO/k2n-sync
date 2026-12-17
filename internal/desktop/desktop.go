// Package desktop registers the app with the operating system: start at
// login, and the k2n-sync:// link the site uses to open the app. Everything
// is per user; nothing needs administrator rights.
package desktop

import (
	"errors"
	"os"
	"path/filepath"
)

// Scheme is the URL scheme the site opens, as in k2n-sync://open.
const Scheme = "k2n-sync"

// ErrUnsupported means this system has no per-user way to do it.
var ErrUnsupported = errors.New("not supported on this system")

// Executable is the running binary, with links resolved: the path that
// start at login and the link handler run.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// writePrivate replaces name with data, creating its folder.
func writePrivate(name string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func removeIfExists(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
