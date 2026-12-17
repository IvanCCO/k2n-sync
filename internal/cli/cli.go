// Package cli parses the k2n-sync command line and wires the agent.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/IvanCCO/k2n-sync/internal/agent"
	"github.com/IvanCCO/k2n-sync/internal/buildinfo"
	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/state"
)

const usage = "k2n-sync [pair | send | watch | ui | update | version] [--folder PATH] [--file-token] [--no-browser] [--base-url URL]"

var modes = map[string]agent.Mode{"pair": agent.Pair, "send": agent.Send, "watch": agent.Watch, "ui": agent.UI}

// Run executes k2n-sync with args. Program output goes to out; open shows a
// URL in the user's browser.
func Run(ctx context.Context, args []string, out io.Writer, open func(string)) error {
	action := "ui"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	switch action {
	case "version":
		fmt.Fprintln(out, buildinfo.Version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprintln(out, usage)
		return nil
	case "send", "watch", "pair", "ui", "update":
	default:
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("k2n-sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	site := fs.String("base-url", deviceapi.DefaultBaseURL, "")
	folder := fs.String("folder", "", "")
	file := fs.Bool("file-token", false, "")
	headless := fs.Bool("no-browser", false, "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return errors.New(usage)
	}
	if *headless {
		open = func(string) {}
	}
	c, err := deviceapi.New(*site)
	if err != nil {
		return err
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return state.ErrConfig
	}
	st, err := state.Load(filepath.Join(dir, "k2n-sync"), c.BaseURL())
	if err != nil {
		return err
	}
	a := agent.New(c, st, c.BaseURL()+"/en/export")
	if action == "update" {
		result, err := a.Update(ctx)
		if err == nil {
			fmt.Fprintln(out, result)
		}
		return err
	}
	if *folder != "" {
		if err := a.ChooseFolder(*folder); err != nil {
			return err
		}
	}
	return a.Run(ctx, modes[action], *file, out, open)
}
