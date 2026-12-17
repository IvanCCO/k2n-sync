package tray

import "testing"

func TestShorten(t *testing.T) {
	if got := shorten("Sending to Notion… 40%", 64); got != "Sending to Notion… 40%" {
		t.Fatal(got)
	}
	if got := shorten("ááááá", 3); got != "áá…" {
		t.Fatal(got)
	}
	var none *Tray
	none.SetStatus("no tray, no panic")
}
