package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
)

func TestInstall(t *testing.T) {
	const payload = "#!/bin/sh\necho 1.2.3\n"
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("token sent on download")
		}
		io.WriteString(w, payload)
	}))
	defer cdn.Close()
	c, err := deviceapi.New(cdn.URL)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(payload))
	r := deviceapi.Release{Version: "1.2.3", URL: cdn.URL + "/download", SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(payload))}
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
	if err = Install(t.Context(), c, bad, path, CheckBinary); !errors.Is(err, ErrChecksum) {
		t.Fatal(err)
	}
	assertContent(path, "anterior")
	bad = r
	bad.Bytes++
	if err = Install(t.Context(), c, bad, path, CheckBinary); !errors.Is(err, ErrChecksum) {
		t.Fatal(err)
	}
	failAfterSwap := func(_ context.Context, p, v string) bool { return p != path }
	if err = Install(t.Context(), c, r, path, failAfterSwap); !errors.Is(err, ErrInstall) {
		t.Fatal(err)
	}
	assertContent(path, "anterior")
	if runtime.GOOS != "windows" {
		if err = Install(t.Context(), c, r, path, CheckBinary); err != nil {
			t.Fatal(err)
		}
		assertContent(path, payload)
		assertContent(path+".previous", "anterior")
	}
}
