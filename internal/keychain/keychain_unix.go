//go:build linux || darwin

package keychain

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
)

// Read returns the secret stored under key, or "" if there is none.
func Read(ctx context.Context, key string) string {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-a", "k2n-sync", "-s", key, "-w")
	} else {
		cmd = exec.CommandContext(ctx, "secret-tool", "lookup", "service", key)
	}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Write stores secret under key and reports whether it reads back intact.
func Write(ctx context.Context, key, secret string) bool {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		// Interactive input keeps the secret out of the process list.
		cmd = exec.CommandContext(ctx, "/usr/bin/security", "-i")
		cmd.Stdin = strings.NewReader("add-generic-password -U -a k2n-sync -s " + key + " -w " + secret + "\n")
	} else {
		cmd = exec.CommandContext(ctx, "secret-tool", "store", "--label=k2n-sync", "service", key)
		cmd.Stdin = strings.NewReader(secret)
	}
	if _, err := cmd.Output(); err != nil {
		return false
	}
	return Read(ctx, key) == secret
}

// Delete removes the secret stored under key, if any.
func Delete(ctx context.Context, key string) {
	if runtime.GOOS == "darwin" {
		_ = exec.CommandContext(ctx, "/usr/bin/security", "delete-generic-password", "-a", "k2n-sync", "-s", key).Run()
	} else {
		_ = exec.CommandContext(ctx, "secret-tool", "clear", "service", key).Run()
	}
}
