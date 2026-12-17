//go:build linux

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxEntries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("PATH", "") // no xdg-mime or update-desktop-database
	exe := `/opt/my "apps"/50% $HOME/k2n-sync`
	if AutostartEnabled() {
		t.Fatal("enabled before Enable")
	}
	if err := EnableAutostart(exe); err != nil || !AutostartEnabled() {
		t.Fatalf("enable: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "config", "autostart", "k2n-sync.desktop"))
	want := `Exec="/opt/my \\"apps\\"/50%% \\$HOME/k2n-sync" background` + "\n"
	if err != nil || !strings.Contains(string(data), want) {
		t.Fatalf("autostart entry:\n%s", data)
	}
	if err := DisableAutostart(); err != nil || AutostartEnabled() {
		t.Fatalf("disable: %v", err)
	}
	if err := DisableAutostart(); err != nil {
		t.Fatal("disable twice:", err)
	}
	if err := RegisterScheme("/usr/bin/k2n-sync"); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "data", "applications", "k2n-sync.desktop"))
	if err != nil || !strings.Contains(string(data), "Exec=\"/usr/bin/k2n-sync\" open %u\n") || !strings.Contains(string(data), "MimeType=x-scheme-handler/k2n-sync;\n") {
		t.Fatalf("handler entry:\n%s", data)
	}
}
