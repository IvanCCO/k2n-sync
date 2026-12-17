package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const entryName = "k2n-sync.desktop"

// xdgDir is an XDG base directory: the variable when it is absolute,
// otherwise fallback under the home folder.
func xdgDir(variable, fallback string) (string, error) {
	if dir := os.Getenv(variable); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, fallback), nil
}

func autostartFile() (string, error) {
	dir, err := xdgDir("XDG_CONFIG_HOME", ".config")
	return filepath.Join(dir, "autostart", entryName), err
}

func handlerFile() (string, error) {
	dir, err := xdgDir("XDG_DATA_HOME", filepath.Join(".local", "share"))
	return filepath.Join(dir, "applications", entryName), err
}

// quoteExec quotes one argument of a desktop entry Exec key.
func quoteExec(arg string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + r.Replace(arg) + `"`
}

func entry(exec, extra string) []byte {
	return []byte("[Desktop Entry]\nType=Application\nName=K2N Sync\nComment=Sends your Kindle highlights to Kindle2Notion\n" +
		"Exec=" + exec + "\nTerminal=false\n" + extra)
}

// EnableAutostart starts exe in the background at login.
func EnableAutostart(exe string) error {
	name, err := autostartFile()
	if err != nil {
		return err
	}
	return writePrivate(name, entry(quoteExec(exe)+" background", "X-GNOME-Autostart-enabled=true\n"))
}

// DisableAutostart stops starting the app at login.
func DisableAutostart() error {
	name, err := autostartFile()
	if err != nil {
		return err
	}
	return removeIfExists(name)
}

// AutostartEnabled reports whether the app starts at login.
func AutostartEnabled() bool {
	name, err := autostartFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(name)
	return err == nil
}

// RegisterScheme makes k2n-sync:// links run exe. Updating the desktop
// database is best effort: some systems pick the entry up on their own.
func RegisterScheme(exe string) error {
	name, err := handlerFile()
	if err != nil {
		return err
	}
	mime := "x-scheme-handler/" + Scheme
	if err := writePrivate(name, entry(quoteExec(exe)+" open %u", "NoDisplay=true\nMimeType="+mime+";\n")); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "xdg-mime", "default", entryName, mime).Run()
	_ = exec.CommandContext(ctx, "update-desktop-database", filepath.Dir(name)).Run()
	return nil
}
