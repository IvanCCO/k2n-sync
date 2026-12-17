package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var fakeToken = "k2n_dev_" + strings.Repeat("x", 43)

func mock(t *testing.T, fn http.HandlerFunc) *client {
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
		if r.Header.Get("K2N-App-Version") != version || r.Header.Get("K2N-Platform") != platform || r.Header.Get("K2N-Arch") != runtime.GOARCH {
			t.Error("invalid headers")
		}
		public := strings.HasPrefix(r.URL.Path, "pair/") || r.URL.Path == "version"
		auth := r.Header.Get("Authorization")
		if public && auth != "" || !public && auth != "Bearer "+fakeToken {
			t.Error("invalid authorization")
		}
		if r.URL.Path == "events" {
			var body struct{ Events []map[string]string }
			data, _ := io.ReadAll(r.Body)
			if json.Unmarshal(data, &body) != nil || len(body.Events) != 1 || bytes.Contains(data, []byte("privado")) || bytes.Contains(data, []byte(fakeToken)) {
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
	c, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func local(t *testing.T, c *client, root string) *agent {
	t.Helper()
	s, err := load(t.TempDir(), c.base)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.authorize(t.Context(), fakeToken, true); err != nil {
		t.Fatal(err)
	}
	return &agent{api: c, state: s, token: fakeToken, scan: func() []string { return []string{root} }, delay: time.Millisecond, backoff: time.Millisecond}
}

func TestPairCLI(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	root := filepath.Join(dir, "Kindle de verão")
	kindle(t, root, "privado")
	var polls int
	var mu sync.Mutex
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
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
			fmt.Fprintf(w, `{"status":"approved","token":%q,"deviceId":"dummy"}`, fakeToken)
		case "me":
			if r.Method != "GET" {
				t.Error("unexpected method")
			}
			io.WriteString(w, `{"plan":{"active":true},"update":{"required":false}}`)
		case "clippings":
			io.WriteString(w, `{"status":"unchanged","importId":"mock"}`)
		default:
			t.Error("unexpected route")
		}
	})
	var log bytes.Buffer
	address := ""
	if err := run(t.Context(), []string{"pair", "--base-url", c.base, "--folder", root, "--file-token"}, &log, func(s string) { address = s }); err != nil {
		t.Fatal(err)
	}
	if address != c.base+"/pt/app/link?code=BCDF-GHJK" || !strings.Contains(log.String(), "BCDF-GHJK") || strings.Contains(log.String(), fakeToken) || strings.Contains(log.String(), "privado") {
		t.Fatal("invalid pairing output")
	}
	s, err := load(filepath.Join(dir, "k2n-sync"), c.base)
	if err != nil || !s.Paired || s.Folder != root || s.FileToken != fakeToken {
		t.Fatal("credential or folder not persisted")
	}
	info, err := os.Stat(s.path())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("insecure mode")
	}
	if err := run(t.Context(), []string{"send", "--no-browser", "--base-url", c.base}, &log, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.revoke(t.Context()); err != nil {
		t.Fatal(err)
	}
	other, _ := load(s.dir, c.base)
	if other.Paired || other.FileToken != "" || other.Digest != "" {
		t.Fatal("incomplete revocation")
	}
}

func acceptComplete(w http.ResponseWriter, r *http.Request, admitted string) bool {
	var body map[string]string
	if json.NewDecoder(r.Body).Decode(&body) != nil || admitted == "" || body["sha256"] != admitted {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":"import_not_found"}`)
		return false
	}
	return true
}

func TestCompleteRejectsMissingOrWrongHash(t *testing.T) {
	for _, body := range []string{"", "{}", `{"sha256":"` + strings.Repeat("b", 64) + `"}`} {
		r := httptest.NewRequest("POST", "/clippings/abc/complete", strings.NewReader(body))
		w := httptest.NewRecorder()
		if acceptComplete(w, r, strings.Repeat("a", 64)) || w.Code != 404 || w.Body.String() != `{"error":"import_not_found"}` {
			t.Fatal("complete without the admission hash should return 404 import_not_found")
		}
	}
}

func TestResumeAndRemount(t *testing.T) {
	root := filepath.Join(t.TempDir(), "USB á")
	content := strings.Repeat("privado", 900001)
	kindle(t, root, content)
	sum := sha256.Sum256([]byte(content))
	var mu sync.Mutex
	var received bytes.Buffer
	var admissions, complete int
	var failed time.Time
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "clippings":
			admissions++
			var b struct {
				SHA256 string
				Bytes  int
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&b) != nil || b.SHA256 != hex.EncodeToString(sum[:]) || b.Bytes != len(content) {
				t.Error("invalid admission")
			}
			if admissions == 2 && time.Since(failed) < 20*time.Millisecond {
				t.Error("no backoff")
			}
			fmt.Fprintf(w, `{"status":"upload","partBytes":524288,"importId":"abc","totalParts":%d,"receivedParts":%d}`, (len(content)+partSize-1)/partSize, received.Len()/partSize)
		case "clippings/abc/complete":
			if !acceptComplete(w, r, hex.EncodeToString(sum[:])) {
				return
			}
			complete++
			if r.Method != "POST" || !bytes.Equal(received.Bytes(), []byte(content)) {
				t.Error("incomplete content")
			}
			if complete == 1 {
				io.WriteString(w, `{"status":"processing"}`)
				return
			}
			io.WriteString(w, `{"status":"imported"}`)
		default:
			if r.Method != "PUT" || r.URL.Path != fmt.Sprintf("clippings/abc/parts/%d", received.Len()/partSize) || r.Header.Get("Content-Type") != "application/octet-stream" || r.ContentLength != int64(min(partSize, len(content)-received.Len())) {
				t.Error("wrong part")
			}
			io.Copy(&received, r.Body)
			if received.Len() == 2*partSize {
				failed = time.Now()
				w.WriteHeader(503)
				return
			}
			fmt.Fprintf(w, `{"received":%d}`, received.Len())
		}
	})
	a := local(t, c, root)
	a.backoff = 20 * time.Millisecond
	if _, err := a.send(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+"-off"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.send(t.Context(), true); err != errMissing {
		t.Fatal(err)
	}
	if err := os.Rename(root+"-off", root); err != nil {
		t.Fatal(err)
	}
	saved, err := load(a.state.dir, c.base)
	if err != nil || saved.Digest != hex.EncodeToString(sum[:]) {
		t.Fatal("missing receipt")
	}
	a.state = saved
	if _, err := a.send(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if admissions != 2 || complete != 2 {
		t.Fatal("invalid resume or deduplication")
	}
}

func TestChangesDuringRead(t *testing.T) {
	root := t.TempDir()
	kindle(t, root, "parcial")
	_, before, err := locate(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	kindle(t, root, "arquivo completo")
	start := time.Now()
	s, err := readStable(t.Context(), root, before, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if time.Since(start) < 40*time.Millisecond || s.info.Size() != 16 {
		t.Fatal("stabilization ignored")
	}
	kindle(t, root, "outra escrita")
	if s.stable() {
		t.Fatal("change ignored")
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{401, errAuth}, {402, errPlan}, {426, errUpdate}, {429, rateLimit(37 * time.Second)}, {422, rejected("invalid_source")}, {503, errOffline},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			root := t.TempDir()
			kindle(t, root, "privado")
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "37")
				w.WriteHeader(tc.status)
				io.WriteString(w, `{"error":"privado"}`)
			})
			a := local(t, c, root)
			if _, err := a.send(t.Context(), false); err != tc.want || a.state.Digest != "" {
				t.Fatalf("resultado %v", err)
			}
		})
	}
}

func TestOffline(t *testing.T) {
	root := t.TempDir()
	kindle(t, root, "privado")
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c, _ := newClient(srv.URL)
	a := local(t, c, root)
	if _, err := a.send(context.Background(), false); err != errOffline || a.state.Digest != "" {
		t.Fatal(err)
	}
}

func TestIncompleteAndMismatch(t *testing.T) {
	root := t.TempDir()
	kindle(t, root, "original")
	var mu sync.Mutex
	var admissions, completions, parts int
	var admitted string
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "clippings":
			admissions++
			var body struct{ SHA256 string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.SHA256 == "" {
				t.Error("admission without hash")
			}
			admitted = body.SHA256
			if admissions == 2 && admitted != fmt.Sprintf("%x", sha256.Sum256([]byte("revisto"))) {
				t.Error("stale hash")
			}
			io.WriteString(w, `{"status":"processing","importId":"abc"}`)
		case "clippings/abc/complete":
			if !acceptComplete(w, r, admitted) {
				return
			}
			completions++
			switch completions {
			case 1:
				if err := os.WriteFile(filepath.Join(root, clipping), []byte("revisto"), 0600); err != nil {
					t.Error(err)
				}
				w.WriteHeader(409)
				io.WriteString(w, `{"error":"sha256_mismatch"}`)
			case 2:
				w.WriteHeader(409)
				io.WriteString(w, `{"error":"source_incomplete","receivedParts":0}`)
			default:
				io.WriteString(w, `{"status":"imported"}`)
			}
		case "clippings/abc/parts/0":
			parts++
			data, _ := io.ReadAll(r.Body)
			if string(data) != "revisto" {
				t.Error("stale part")
			}
		default:
			t.Error("unexpected route")
		}
	})
	a := local(t, c, root)
	if _, err := a.send(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if admissions != 2 || completions != 3 || parts != 1 {
		t.Fatal("resume")
	}
}

func TestRevokedCLI(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	root := filepath.Join(dir, "USB")
	kindle(t, root, "privado")
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "clippings":
			w.WriteHeader(401)
		case "pair/start":
			w.WriteHeader(503)
		default:
			t.Error("unexpected route")
		}
	})
	state, _ := load(filepath.Join(dir, "k2n-sync"), c.base)
	state.Folder = root
	if err := state.authorize(t.Context(), fakeToken, true); err != nil {
		t.Fatal(err)
	}
	err := run(t.Context(), []string{"send", "--base-url", c.base, "--no-browser"}, io.Discard, nil)
	if err != errOffline {
		t.Fatal(err)
	}
	saved, err := load(state.dir, c.base)
	if err != nil || saved.Paired || saved.FileToken != "" || saved.Folder != root {
		t.Fatal("revocation")
	}
}

func TestPlanPause(t *testing.T) {
	root := t.TempDir()
	kindle(t, root, "privado")
	var admissions, checks int
	var mu sync.Mutex
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "clippings":
			admissions++
			w.WriteHeader(402)
		case "me":
			checks++
			io.WriteString(w, `{"accountUrl":"/account","plan":{"active":false}}`)
		default:
			t.Error("unexpected route")
		}
	})
	a := local(t, c, root)
	for _, watch := range []bool{true, true, false, true} {
		if _, err := a.send(t.Context(), watch); err != errPlan {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if checks != 1 || admissions != 1 || a.account != c.base+"/account" || a.state.Digest != "" {
		t.Fatal("inactive plan without pause")
	}
}

func TestWatch(t *testing.T) {
	root := t.TempDir()
	kindle(t, root, "privado")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "clippings" {
			t.Error("unexpected route")
		}
		w.WriteHeader(503)
	})
	a := local(t, c, root)
	var out bytes.Buffer
	done := make(chan error, 1)
	addr := make(chan string, 1)
	go func() { done <- a.watch(ctx, true, &out, func(url string) { addr <- url }) }()
	var address string
	select {
	case address = <-addr:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("no panel")
	}
	res, err := http.Get(address + "?status")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal(err)
	}
}

func TestPairFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{403, errExpired}, {404, errExpired}, {410, errExpired}, {429, rateLimit(10 * time.Second)},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "10")
				w.WriteHeader(tc.status)
			})
			if token, err := c.poll(t.Context(), "privado"); token != "" || err != tc.want {
				t.Fatal(err)
			}
		})
	}
}

func TestUpdateRequiredStopsUploads(t *testing.T) {
	root := t.TempDir()
	kindle(t, root, "privado")
	var mu sync.Mutex
	admissions := 0
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		admissions++
		w.WriteHeader(426)
	})
	a := local(t, c, root)
	for range 2 {
		if _, err := a.send(t.Context(), true); err != errUpdate {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if admissions != 1 {
		t.Fatal("repeated upload")
	}
}
