package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/devicetest"
	"github.com/IvanCCO/k2n-sync/internal/kindle"
	"github.com/IvanCCO/k2n-sync/internal/state"
)

func local(t *testing.T, c *deviceapi.Client, root string) *Agent {
	t.Helper()
	s, err := state.Load(t.TempDir(), c.BaseURL())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Authorize(t.Context(), devicetest.Token, true); err != nil {
		t.Fatal(err)
	}
	return &Agent{api: c, state: s, token: devicetest.Token, scan: func() []string { return []string{root} }, delay: time.Millisecond, backoff: time.Millisecond, poll: time.Millisecond}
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
	devicetest.Kindle(t, root, content)
	sum := sha256.Sum256([]byte(content))
	var mu sync.Mutex
	var received bytes.Buffer
	var admissions, complete int
	var failed time.Time
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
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
			fmt.Fprintf(w, `{"status":"upload","partBytes":524288,"importId":"abc","totalParts":%d,"receivedParts":%d}`, (len(content)+deviceapi.PartSize-1)/deviceapi.PartSize, received.Len()/deviceapi.PartSize)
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
		case "clippings/abc/deliver":
			io.WriteString(w, `{"status":"up_to_date"}`)
		default:
			if r.Method != "PUT" || r.URL.Path != fmt.Sprintf("clippings/abc/parts/%d", received.Len()/deviceapi.PartSize) || r.Header.Get("Content-Type") != "application/octet-stream" || r.ContentLength != int64(min(deviceapi.PartSize, len(content)-received.Len())) {
				t.Error("wrong part")
			}
			io.Copy(&received, r.Body)
			if received.Len() == 2*deviceapi.PartSize {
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
	if _, err := a.send(t.Context(), true); !errors.Is(err, kindle.ErrMissing) {
		t.Fatal(err)
	}
	if err := os.Rename(root+"-off", root); err != nil {
		t.Fatal(err)
	}
	saved, err := state.Load(a.state.Dir(), c.BaseURL())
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

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{401, deviceapi.ErrAuth}, {402, deviceapi.ErrPlan}, {426, deviceapi.ErrUpdate}, {429, deviceapi.RateLimitError(37 * time.Second)}, {422, deviceapi.RejectedError("invalid_source")}, {503, deviceapi.ErrOffline},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			root := t.TempDir()
			devicetest.Kindle(t, root, "privado")
			c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "37")
				w.WriteHeader(tc.status)
				io.WriteString(w, `{"error":"privado"}`)
			})
			a := local(t, c, root)
			if _, err := a.send(t.Context(), false); !errors.Is(err, tc.want) || a.state.Digest != "" {
				t.Fatalf("resultado %v", err)
			}
		})
	}
}

func TestOffline(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c, _ := deviceapi.New(srv.URL)
	a := local(t, c, root)
	if _, err := a.send(context.Background(), false); !errors.Is(err, deviceapi.ErrOffline) || a.state.Digest != "" {
		t.Fatal(err)
	}
}

func TestIncompleteAndMismatch(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "original")
	var mu sync.Mutex
	var admissions, completions, parts int
	var admitted string
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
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
				if err := os.WriteFile(filepath.Join(root, kindle.ClippingsPath), []byte("revisto"), 0600); err != nil {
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
		case "clippings/abc/deliver":
			io.WriteString(w, `{"status":"up_to_date"}`)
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

func TestPlanPause(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	var admissions, checks int
	var mu sync.Mutex
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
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
		if _, err := a.send(t.Context(), watch); !errors.Is(err, deviceapi.ErrPlan) {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if checks != 1 || admissions != 1 || a.account != c.BaseURL()+"/account" || a.state.Digest != "" {
		t.Fatal("inactive plan without pause")
	}
}

func TestWatch(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "me":
			io.WriteString(w, `{"accountUrl":"/account","plan":{"active":true}}`)
		case "clippings":
			w.WriteHeader(503)
		default:
			t.Error("unexpected route")
		}
	})
	a := local(t, c, root)
	var out bytes.Buffer
	done := make(chan error, 1)
	addr := make(chan string, 1)
	go func() { done <- a.watch(ctx, UI, &out, func(url string) { addr <- url }) }()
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
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestUpdateRequiredStopsUploads(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	var mu sync.Mutex
	admissions := 0
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		admissions++
		w.WriteHeader(426)
	})
	a := local(t, c, root)
	for range 2 {
		if _, err := a.send(t.Context(), true); !errors.Is(err, deviceapi.ErrUpdate) {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if admissions != 1 {
		t.Fatal("repeated upload")
	}
}

func TestPairShowsTheCode(t *testing.T) {
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "pair/start":
			io.WriteString(w, `{"deviceCode":"privado","userCode":"BCDF-GHJK","verifyUrl":"/en/app/link?code=BCDF-GHJK","interval":1,"expiresIn":10}`)
		case "pair/poll":
			fmt.Fprintf(w, `{"status":"approved","token":%q}`, devicetest.Token)
		case "me":
			io.WriteString(w, `{"plan":{"active":true}}`)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	})
	s, err := state.Load(t.TempDir(), c.BaseURL())
	if err != nil {
		t.Fatal(err)
	}
	a := New(c, s, c.BaseURL()+"/en/export")
	var status, notes []string
	a.OnStatus = func(text string) { status = append(status, text) }
	a.Notify = func(title, body string) { notes = append(notes, title+": "+body) }
	linked := false
	a.OnLinked = func() { linked = true }
	if err := a.Run(t.Context(), Pair, true, io.Discard, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if len(status) != 1 || status[0] != "Confirm code BCDF-GHJK in your browser" ||
		len(notes) != 1 || !strings.Contains(notes[0], "BCDF-GHJK") || !linked {
		t.Fatalf("status %q, notifications %q, linked %v", status, notes, linked)
	}
}
