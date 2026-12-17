//go:build linux || darwin

package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func private(info os.FileInfo) bool { return info.Mode().Perm()&0077 == 0 }
func secure(name string) bool       { return os.Chmod(name, 0600) == nil }

func credential(ctx context.Context, key, token string) string {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		if token == "" {
			cmd = exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-a", "k2n-sync", "-s", key, "-w")
		} else {
			// Interactive input keeps the secret out of the process list.
			cmd = exec.CommandContext(ctx, "/usr/bin/security", "-i")
			cmd.Stdin = strings.NewReader("add-generic-password -U -a k2n-sync -s " + key + " -w " + token + "\n")
		}
	} else if token == "" {
		cmd = exec.CommandContext(ctx, "secret-tool", "lookup", "service", key)
	} else {
		cmd = exec.CommandContext(ctx, "secret-tool", "store", "--label=k2n-sync", "service", key)
		cmd.Stdin = strings.NewReader(token)
	}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	if token != "" {
		return credential(ctx, key, "")
	}
	return strings.TrimSpace(string(out))
}

func removeCredential(ctx context.Context, key string) {
	if runtime.GOOS == "darwin" {
		_ = exec.CommandContext(ctx, "/usr/bin/security", "delete-generic-password", "-a", "k2n-sync", "-s", key).Run()
	} else {
		_ = exec.CommandContext(ctx, "secret-tool", "clear", "service", key).Run()
	}
}
