package panel

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPanel(t *testing.T) {
	p := New()
	p.SetStatus("ok")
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
	if post("http://"+host, host, "/private") != 202 || (<-p.Commands()).Folder != "/usb/Verão" {
		t.Fatal("folder")
	}
}
