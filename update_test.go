package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUpdate(t *testing.T) {
	const payload = "#!/bin/sh\necho 1.2.3\n"
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("token sent on download")
		}
		io.WriteString(w, payload)
	}))
	defer cdn.Close()
	c, err := newClient(cdn.URL)
	if err != nil {
		t.Fatal(err)
	}
	api := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "version" || r.Method != "GET" {
			t.Error("invalid route")
		}
		fmt.Fprintf(w, `{"latestVersion":"1.2.3","platforms":{"%s-%s":{"url":%q,"sha256":"%x","bytes":%d}}}`, runtime.GOOS, runtime.GOARCH, cdn.URL+"/download", sha256.Sum256([]byte(payload)), len(payload))
	})
	r, err := api.latest(t.Context())
	if err != nil || r.Version != "1.2.3" || r.Bytes != int64(len(payload)) {
		t.Fatal("manifest")
	}
	path := filepath.Join(t.TempDir(), "k2n-sync")
	if err = os.WriteFile(path, []byte("anterior"), 0700); err != nil {
		t.Fatal(err)
	}
	assertContent := func(p, expected string) {
		t.Helper()
		content, err := os.ReadFile(p)
		if err != nil || string(content) != expected {
			t.Fatal("wrong version")
		}
	}
	bad := r
	bad.SHA256 = strings.Repeat("0", 64)
	if err = install(t.Context(), c, bad, path, checkBinary); err != errChecksum {
		t.Fatal(err)
	}
	assertContent(path, "anterior")
	bad = r
	bad.Bytes++
	if err = install(t.Context(), c, bad, path, checkBinary); err != errChecksum {
		t.Fatal(err)
	}
	failAfterSwap := func(_ context.Context, p, v string) bool { return p != path }
	if err = install(t.Context(), c, r, path, failAfterSwap); err != errInstall {
		t.Fatal(err)
	}
	assertContent(path, "anterior")
	if runtime.GOOS != "windows" {
		if err = install(t.Context(), c, r, path, checkBinary); err != nil {
			t.Fatal(err)
		}
		assertContent(path, payload)
		assertContent(path+".previous", "anterior")
	}
}

func TestOrigins(t *testing.T) {
	for _, site := range []string{"http://example.org", "https://user@example.org", "https://example.org/path", "file:///bin"} {
		if _, err := newClient(site); err == nil {
			t.Fatal("origin accepted")
		}
	}
	c, _ := newClient("http://127.0.0.1:8080")
	if _, err := c.resolve("https://example.org"); err == nil {
		t.Fatal("invalid code origin")
	}
}

func TestPanel(t *testing.T) {
	p := panel{commands: make(chan command, 1)}
	p.status.Store("ok")
	const host = "127.0.0.1:9182"
	handler := p.handler(host, "/private")
	post := func(origin, host, path string) int {
		form := url.Values{"action": {"folder"}, "folder": {"/usb/Verão"}}
		r := httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(form.Encode()))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if post("https://example.org", host, "/private") != 403 || post("http://"+host, "example.org", "/private") != 404 || post("http://"+host, host, "/wrong") != 404 {
		t.Fatal("origin check")
	}
	if post("http://"+host, host, "/private") != 202 || (<-p.commands).folder != "/usb/Verão" {
		t.Fatal("folder")
	}
}
