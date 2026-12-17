// Command k2n-sync sends a Kindle's highlights to Kindle2Notion.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/IvanCCO/k2n-sync/internal/cli"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := cli.Run(ctx, os.Args[1:], os.Stdout, cli.OpenBrowser); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
