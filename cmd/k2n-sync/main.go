// Command k2n-sync sends a Kindle's highlights to Kindle2Notion.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/IvanCCO/k2n-sync/internal/cli"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

func main() {
	os.Exit(run())
}

func run() int {
	attachConsole()
	// SIGTERM comes at logout and from service managers.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	err := cli.Run(ctx, os.Args[1:], os.Stdout, cli.OpenBrowser)
	if err == nil || ctx.Err() != nil {
		return exitOK
	}
	fmt.Fprintln(os.Stderr, err)
	var usage cli.UsageError
	if errors.As(err, &usage) {
		fmt.Fprintln(os.Stderr, `Run "k2n-sync --help" for usage.`)
		return exitUsage
	}
	return exitError
}
