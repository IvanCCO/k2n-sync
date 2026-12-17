package notify

import (
	"context"
	"os/exec"
)

type sender struct{}

// send uses AppleScript. The text travels as arguments, never as script.
func (sender) send(ctx context.Context, title, body string) error {
	return exec.CommandContext(ctx, "/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
		"-e", "end run",
		title, body).Run()
}
