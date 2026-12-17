package desktop

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
)

const agentLabel = "com.github.ivancco.k2n-sync"

func agentFile() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist"), err
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// EnableAutostart starts exe in the background at login, as a launch agent.
func EnableAutostart(exe string) error {
	name, err := agentFile()
	if err != nil {
		return err
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + agentLabel + `</string>
	<key>ProgramArguments</key><array><string>` + escape(exe) + `</string><string>background</string></array>
	<key>RunAtLoad</key><true/>
	<key>ProcessType</key><string>Interactive</string>
</dict>
</plist>
`
	return writePrivate(name, []byte(plist))
}

// DisableAutostart stops starting the app at login.
func DisableAutostart() error {
	name, err := agentFile()
	if err != nil {
		return err
	}
	return removeIfExists(name)
}

// AutostartEnabled reports whether the app starts at login.
func AutostartEnabled() bool {
	name, err := agentFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(name)
	return err == nil
}

// RegisterScheme does nothing on macOS: the app bundle declares the scheme
// in its Info.plist, and the system reads it when the app is installed.
func RegisterScheme(string) error { return nil }
