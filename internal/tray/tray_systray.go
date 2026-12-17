//go:build (darwin && cgo) || linux || windows

package tray

import "fyne.io/systray"

// Run shows the icon and runs work in another goroutine; it returns once
// work returns. Call it from the main goroutine: macOS draws the menu bar
// only from the main thread.
func Run(m Menu, work func(*Tray)) {
	if !available() {
		work(nil)
		return
	}
	t := &Tray{}
	systray.Run(func() {
		systray.SetTemplateIcon(templateIcon, icon)
		systray.SetTooltip("K2N Sync")
		status := systray.AddMenuItem("Starting…", "")
		status.Disable()
		t.mu.Lock()
		t.setStatus = func(text string) {
			status.SetTitle(text)
			systray.SetTooltip("K2N Sync: " + text)
		}
		t.mu.Unlock()
		systray.AddSeparator()
		send := systray.AddMenuItem("Send now", "Check the Kindle and send new highlights")
		panel := systray.AddMenuItem("Open panel", "")
		library := systray.AddMenuItem("Open Kindle2Notion", "Your library on the site")
		systray.AddSeparator()
		autostart := systray.AddMenuItemCheckbox("Start at login", "", m.AutostartOn())
		quit := systray.AddMenuItem("Quit", "")
		go func() {
			for {
				select {
				case <-send.ClickedCh:
					go m.SendNow()
				case <-panel.ClickedCh:
					go m.OpenPanel()
				case <-library.ClickedCh:
					go m.OpenLibrary()
				case <-autostart.ClickedCh:
					on := !autostart.Checked()
					if m.Autostart(on) == nil {
						if on {
							autostart.Check()
						} else {
							autostart.Uncheck()
						}
					}
				case <-quit.ClickedCh:
					go m.Quit()
				}
			}
		}()
		listenForURLs(m.OpenPanel)
		go func() {
			work(t)
			systray.Quit()
		}()
	}, nil)
}
