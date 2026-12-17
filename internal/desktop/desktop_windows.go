package desktop

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "K2N Sync"
	classes  = `Software\Classes\` + Scheme
)

func quote(path string) string { return `"` + path + `"` }

// EnableAutostart starts exe in the background at login.
func EnableAutostart(exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValue, quote(exe)+" background")
}

// DisableAutostart stops starting the app at login.
func DisableAutostart() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err = k.DeleteValue(runValue); errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// AutostartEnabled reports whether the app starts at login.
func AutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(runValue)
	return err == nil
}

// RegisterScheme makes k2n-sync:// links run exe, for this user only.
func RegisterScheme(exe string) error {
	root, _, err := registry.CreateKey(registry.CURRENT_USER, classes, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.SetStringValue("", "URL:K2N Sync"); err != nil {
		return err
	}
	if err = root.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}
	command, _, err := registry.CreateKey(registry.CURRENT_USER, classes+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer command.Close()
	return command.SetStringValue("", quote(exe)+` open "%1"`)
}
