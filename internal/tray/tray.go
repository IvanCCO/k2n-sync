// Package tray shows the app's icon and menu in the system tray (the menu
// bar on macOS). Where there is no tray, Run just does the work.
package tray

//go:generate go run icongen.go

import "sync"

// Menu holds what the menu items do. Each runs in its own goroutine.
type Menu struct {
	SendNow, OpenPanel, OpenLibrary, Quit func()
	// Autostart turns start at login on or off; AutostartOn reports it.
	Autostart   func(on bool) error
	AutostartOn func() bool
}

// Tray is the running icon. A nil *Tray, or one without a system tray, does
// nothing.
type Tray struct {
	mu        sync.Mutex
	setStatus func(string)
}

// SetStatus shows text as the first, disabled menu item and the tooltip.
func (t *Tray) SetStatus(text string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.setStatus != nil {
		t.setStatus(shorten(text, 64))
	}
}

func shorten(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n-1]) + "…"
}
