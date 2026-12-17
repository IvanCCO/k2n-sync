package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/IvanCCO/k2n-sync/internal/devicetest"
)

// deliveryServer imports every file as "abc" and answers deliver calls with
// answers, in order, repeating the last one. It records the deliver bodies.
func deliveryServer(t *testing.T, answers ...string) (*sync.Mutex, *[]map[string]string, func(w http.ResponseWriter, r *http.Request)) {
	t.Helper()
	var mu sync.Mutex
	var calls []map[string]string
	return &mu, &calls, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "clippings":
			io.WriteString(w, `{"status":"unchanged","importId":"abc"}`)
		case "clippings/abc/deliver":
			var body map[string]string
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body["sha256"]) != 64 {
				t.Error("invalid deliver body")
			}
			calls = append(calls, body)
			io.WriteString(w, answers[min(len(calls), len(answers))-1])
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	}
}

func TestDeliverFollowsTheServer(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	mu, calls, handler := deliveryServer(t,
		`{"status":"preparing","after":"0b6c2b8e-8f8f-4f7e-9a5e-2f5b8c1d2e3f","continuation":"next"}`,
		`{"status":"preparing"}`,
		`{"status":"sending","completed":1,"total":4}`,
		`{"status":"sent","books":2,"highlights":5}`,
	)
	a := local(t, devicetest.Server(t, handler), root)
	var notes []string
	a.Notify = func(title, body string) { notes = append(notes, title+": "+body) }
	result, err := a.send(t.Context(), true)
	if err != nil || result != "Sent 5 highlights from 2 books to Notion." {
		t.Fatalf("send = %q, %v", result, err)
	}
	if a.state.Delivered != a.state.Digest || a.state.ImportID != "abc" {
		t.Fatal("delivery not recorded")
	}
	want := []string{"Syncing your Kindle: Sending your highlights to Notion…", "Highlights in Notion: Sent 5 highlights from 2 books to Notion."}
	if !slices.Equal(notes, want) {
		t.Fatalf("notifications %q", notes)
	}
	mu.Lock()
	got := slices.Clone(*calls)
	mu.Unlock()
	if len(got) != 4 || got[0]["after"] != "" || got[1]["after"] == "" || got[1]["continuation"] != "next" || got[2]["after"] != "" || got[3]["continuation"] != "" {
		t.Fatalf("cursor not passed back only after preparing: %v", got)
	}
	// Nothing changed: no new delivery.
	if _, err := a.send(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*calls) != 4 {
		t.Fatal("delivered twice")
	}
}

func TestDeliverWaitsForTheSite(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	mu, calls, handler := deliveryServer(t, `{"status":"action_required","reason":"review","url":"/en/export"}`)
	c := devicetest.Server(t, handler)
	a := local(t, c, root)
	var notes int
	a.Notify = func(string, string) { notes++ }
	for _, watch := range []bool{true, true, true} {
		result, err := a.send(t.Context(), watch)
		if err != nil || result != "Some books need a quick review on Kindle2Notion before sending. • "+c.BaseURL()+"/en/export" {
			t.Fatalf("send = %q, %v", result, err)
		}
	}
	mu.Lock()
	n := len(*calls)
	mu.Unlock()
	if n != 1 || a.state.Delivered != "" || a.ActionURL() != c.BaseURL()+"/en/export" {
		t.Fatalf("%d deliver calls; a held delivery must wait", n)
	}
	// "Send now" asks again at once.
	if _, err := a.send(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*calls) != 2 || notes != 3 {
		t.Fatalf("manual send: %d calls, %d notifications", len(*calls), notes)
	}
}

func TestDeliverUploadsAgainWhenTheImportIsGone(t *testing.T) {
	root := t.TempDir()
	devicetest.Kindle(t, root, "privado")
	var mu sync.Mutex
	admissions, delivers := 0, 0
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "clippings":
			admissions++
			fmt.Fprintf(w, `{"status":"unchanged","importId":"id%d"}`, admissions)
		case "clippings/id1/deliver":
			delivers++
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"import_not_found"}`)
		case "clippings/id2/deliver":
			delivers++
			io.WriteString(w, `{"status":"up_to_date"}`)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	})
	a := local(t, c, root)
	if _, err := a.send(t.Context(), true); err != nil || a.state.Digest != "" {
		t.Fatalf("import not forgotten: %v", err)
	}
	if result, err := a.send(t.Context(), true); err != nil || result != "Notion is up to date." || a.state.ImportID != "id2" {
		t.Fatalf("send = %q, %v", result, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if admissions != 2 || delivers != 2 {
		t.Fatal("no new admission")
	}
}
