package instance

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOneCopy(t *testing.T) {
	dir := t.TempDir()
	first, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(dir); !errors.Is(err, ErrRunning) {
		t.Fatalf("second lock: %v", err)
	}
	if _, err := Address(t.Context(), dir, 300*time.Millisecond); err == nil {
		t.Fatal("address before Publish")
	}
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/secret" || r.URL.RawQuery != "status" {
			w.WriteHeader(404)
		}
	}))
	defer panel.Close()
	if err := first.Publish(panel.URL + "/secret"); err != nil {
		t.Fatal(err)
	}
	if got, err := Address(t.Context(), dir, time.Second); err != nil || got != panel.URL+"/secret" {
		t.Fatalf("address = %q, %v", got, err)
	}
	first.Release()
	if _, err := os.Stat(filepath.Join(dir, "instance.address")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("address kept after Release")
	}
	again, err := Acquire(dir)
	if err != nil {
		t.Fatal("lock not freed:", err)
	}
	again.Release()
}

func TestOnlyLoopbackPanels(t *testing.T) {
	dir := t.TempDir()
	for _, address := range []string{"https://example.com/x", "http://localhost:1/x", "http://127.0.0.1:1/x?y"} {
		if err := os.WriteFile(filepath.Join(dir, "instance.address"), []byte(address), 0600); err != nil {
			t.Fatal(err)
		}
		if got, ok := alive(t.Context(), dir); ok {
			t.Fatalf("accepted %q", got)
		}
	}
}
