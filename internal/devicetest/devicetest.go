// Package devicetest has fixtures for tests: a fake device API that checks
// every request the app makes, and a fake Kindle drive.
package devicetest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/IvanCCO/k2n-sync/internal/buildinfo"
	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
)

// Token is a well-formed device token.
var Token = "k2n_dev_" + strings.Repeat("x", 43)

// Server starts a fake device API and returns a client for it. Every request
// must carry the app headers and, except on public routes, Token. Events are
// checked and accepted; any other request goes to fn with the
// "/api/device/" prefix removed from the path. The word "privado" stands for
// private data that must never reach an event.
func Server(t *testing.T, fn http.HandlerFunc) *deviceapi.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/device/") {
			t.Error("unexpected route")
			w.WriteHeader(400)
			return
		}
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/api/device/")
		platform := runtime.GOOS
		if platform == "darwin" {
			platform = "macos"
		}
		if r.Header.Get("K2N-App-Version") != buildinfo.Version || r.Header.Get("K2N-Platform") != platform || r.Header.Get("K2N-Arch") != runtime.GOARCH {
			t.Error("invalid headers")
		}
		public := strings.HasPrefix(r.URL.Path, "pair/") || r.URL.Path == "version"
		auth := r.Header.Get("Authorization")
		if public && auth != "" || !public && auth != "Bearer "+Token {
			t.Error("invalid authorization")
		}
		if r.URL.Path == "events" {
			var body struct{ Events []map[string]string }
			data, _ := io.ReadAll(r.Body)
			if json.Unmarshal(data, &body) != nil || len(body.Events) != 1 || bytes.Contains(data, []byte("privado")) || bytes.Contains(data, []byte(Token)) {
				t.Error("invalid event")
			}
			for _, e := range body.Events {
				for key := range e {
					if key != "type" && key != "errorCode" {
						t.Error("unexpected field")
					}
				}
				if e["type"] == "" {
					t.Error("event without type")
				}
			}
			w.WriteHeader(202)
			return
		}
		fn(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := deviceapi.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Kindle writes content as the highlights file of a drive mounted at root
// and returns the file path.
func Kindle(t *testing.T, root string, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "documents"), 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, "documents", "My Clippings.txt")
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}
