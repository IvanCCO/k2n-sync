package deviceapi_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/devicetest"
)

func TestPollFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{403, deviceapi.ErrExpired}, {404, deviceapi.ErrExpired}, {410, deviceapi.ErrExpired}, {429, deviceapi.RateLimitError(10 * time.Second)},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "10")
				w.WriteHeader(tc.status)
			})
			if token, err := c.Poll(t.Context(), "privado"); token != "" || !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestLatest(t *testing.T) {
	const payload = "#!/bin/sh\necho 1.2.3\n"
	c := devicetest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "version" || r.Method != "GET" {
			t.Error("invalid route")
		}
		fmt.Fprintf(w, `{"latestVersion":"1.2.3","platforms":{"%s-%s":{"url":"https://example.org/download","sha256":"%x","bytes":%d}}}`, runtime.GOOS, runtime.GOARCH, sha256.Sum256([]byte(payload)), len(payload))
	})
	r, err := c.Latest(t.Context())
	if err != nil || r.Version != "1.2.3" || r.Bytes != int64(len(payload)) || r.URL != "https://example.org/download" {
		t.Fatal("manifest")
	}
}
