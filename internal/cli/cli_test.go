package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/IvanCCO/k2n-sync/internal/buildinfo"
	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/devicetest"
	"github.com/IvanCCO/k2n-sync/internal/state"
)

func TestPairCLI(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	root := filepath.Join(dir, "Kindle de verão")
	devicetest.Kindle(t, root, "privado")
	var polls int
	var mu sync.Mutex
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		data, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "pair/start":
			if r.Method != "POST" || string(data) != `{"lang":"en"}` {
				t.Error("invalid start")
			}
			io.WriteString(w, `{"deviceCode":"privado","userCode":"BCDF-GHJK","verifyUrl":"/pt/app/link?code=BCDF-GHJK","interval":1,"expiresIn":10}`)
		case "pair/poll":
			if string(data) != `{"deviceCode":"privado"}` {
				t.Error("invalid poll")
			}
			polls++
			if polls == 1 {
				io.WriteString(w, `{"status":"pending"}`)
				return
			}
			fmt.Fprintf(w, `{"status":"approved","token":%q,"deviceId":"dummy"}`, devicetest.Token)
		case "me":
			if r.Method != "GET" {
				t.Error("unexpected method")
			}
			io.WriteString(w, `{"plan":{"active":true},"update":{"required":false}}`)
		case "clippings":
			io.WriteString(w, `{"status":"unchanged","importId":"mock"}`)
		case "clippings/mock/deliver":
			io.WriteString(w, `{"status":"up_to_date"}`)
		default:
			t.Error("unexpected route")
		}
	})
	var log bytes.Buffer
	address := ""
	if err := Run(t.Context(), []string{"pair", "--base-url", c.BaseURL(), "--folder", root, "--file-token"}, &log, func(s string) { address = s }); err != nil {
		t.Fatal(err)
	}
	if address != c.BaseURL()+"/pt/app/link?code=BCDF-GHJK" || !strings.Contains(log.String(), "BCDF-GHJK") || strings.Contains(log.String(), devicetest.Token) || strings.Contains(log.String(), "privado") {
		t.Fatal("invalid pairing output")
	}
	s, err := state.Load(filepath.Join(dir, "k2n-sync"), c.BaseURL())
	if err != nil || !s.Paired || s.Folder != root || s.FileToken != devicetest.Token {
		t.Fatal("credential or folder not persisted")
	}
	info, err := os.Stat(s.Path())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("insecure mode")
	}
	if err := Run(t.Context(), []string{"send", "--no-browser", "--base-url", c.BaseURL()}, &log, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(t.Context()); err != nil {
		t.Fatal(err)
	}
	other, _ := state.Load(s.Dir(), c.BaseURL())
	if other.Paired || other.FileToken != "" || other.Digest != "" {
		t.Fatal("incomplete revocation")
	}
}

func TestRevokedCLI(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	root := filepath.Join(dir, "USB")
	devicetest.Kindle(t, root, "privado")
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "clippings":
			w.WriteHeader(401)
		case "pair/start":
			w.WriteHeader(503)
		default:
			t.Error("unexpected route")
		}
	})
	st, _ := state.Load(filepath.Join(dir, "k2n-sync"), c.BaseURL())
	st.Folder = root
	if err := st.Authorize(t.Context(), devicetest.Token, true); err != nil {
		t.Fatal(err)
	}
	err := Run(t.Context(), []string{"send", "--base-url", c.BaseURL(), "--no-browser"}, io.Discard, nil)
	if !errors.Is(err, deviceapi.ErrOffline) {
		t.Fatal(err)
	}
	saved, err := state.Load(st.Dir(), c.BaseURL())
	if err != nil || saved.Paired || saved.FileToken != "" || saved.Folder != root {
		t.Fatal("revocation")
	}
}

// selfupdate.CheckBinary compares this output with the release version.
func TestVersionPrintsOnlyTheVersion(t *testing.T) {
	var out bytes.Buffer
	if err := Run(t.Context(), []string{"version"}, &out, nil); err != nil || out.String() != buildinfo.Version+"\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"send", "extra"}, {"--unknown"}, {"open", "https://example.com"}, {"open", "k2n-sync://open", "x"}, {"autostart"}, {"autostart", "maybe"}} {
		var usage UsageError
		if err := Run(t.Context(), args, io.Discard, nil); !errors.As(err, &usage) {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestAutostartCLI(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	var out bytes.Buffer
	for _, step := range []struct{ arg, want string }{
		{"status", "off\n"}, {"on", "Start at login is on.\n"}, {"status", "on\n"}, {"off", "Start at login is off.\n"}, {"status", "off\n"},
	} {
		out.Reset()
		if err := Run(t.Context(), []string{"autostart", step.arg}, &out, nil); err != nil || out.String() != step.want {
			t.Fatalf("autostart %s = %q, %v", step.arg, out.String(), err)
		}
	}
	s, err := state.Load(filepath.Join(dir, "k2n-sync"), "https://www.kindletwonotion.com")
	if err != nil || !s.Autostart {
		t.Fatal("the user's choice was not kept")
	}
}
