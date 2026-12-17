package tray

import "github.com/godbus/dbus/v5"

// available reports whether there is a session bus to show the icon on.
// Without one (SSH, a bare window manager) systray crashes when it quits.
func available() bool {
	_, err := dbus.SessionBus()
	return err == nil
}
