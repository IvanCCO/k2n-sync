package deviceapi

import "testing"

func TestOrigins(t *testing.T) {
	for _, site := range []string{"http://example.org", "https://user@example.org", "https://example.org/path", "file:///bin"} {
		if _, err := New(site); err == nil {
			t.Fatal("origin accepted")
		}
	}
	c, _ := New("http://127.0.0.1:8080")
	if _, err := c.resolve("https://example.org"); err == nil {
		t.Fatal("invalid code origin")
	}
}
