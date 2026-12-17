// Package cli builds the k2n-sync command tree and wires the agent.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/IvanCCO/k2n-sync/internal/agent"
	"github.com/IvanCCO/k2n-sync/internal/buildinfo"
	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/state"
)

func init() {
	// A double click on Windows starts the panel; cobra would otherwise stop
	// and tell the user to open a terminal.
	cobra.MousetrapHelpText = ""
}

// UsageError is a mistake on the command line, such as an unknown command,
// flag or argument.
type UsageError struct{ Err error }

func (e UsageError) Error() string { return e.Err.Error() }

func (e UsageError) Unwrap() error { return e.Err }

func noArgs(cmd *cobra.Command, args []string) error {
	if err := cobra.NoArgs(cmd, args); err != nil {
		return UsageError{err}
	}
	return nil
}

// Run executes k2n-sync with args. Program output goes to out; open shows a
// URL in the user's browser.
func Run(ctx context.Context, args []string, out io.Writer, open func(string)) error {
	cmd := newRootCommand(open)
	cmd.SetArgs(args)
	cmd.SetOut(out)
	cmd.SetErr(out)
	return cmd.ExecuteContext(ctx)
}

type options struct {
	baseURL, folder      string
	fileToken, noBrowser bool
	open                 func(string)
}

func newRootCommand(open func(string)) *cobra.Command {
	o := &options{open: open}
	root := &cobra.Command{
		Use:   "k2n-sync",
		Short: "Send your Kindle highlights to Kindle2Notion",
		Long: "k2n-sync watches for a Kindle connected over USB, sends its highlights\n" +
			"file (documents/My Clippings.txt) to your Kindle2Notion library and on to\n" +
			"Notion.\n\n" +
			"With no command it runs \"ui\": the tray icon and the local panel. When\n" +
			"K2N Sync is already running, it opens the panel of the running copy.",
		Args:          noArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          o.runDesktop(agent.UI),
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return UsageError{err} })
	flags := root.PersistentFlags()
	flags.StringVar(&o.baseURL, "base-url", deviceapi.DefaultBaseURL, "server origin (HTTPS, or HTTP on loopback)")
	flags.StringVar(&o.folder, "folder", "", `drive folder that contains "documents", or "auto" to detect it`)
	flags.BoolVar(&o.fileToken, "file-token", false, "keep the device token in a private file instead of the system keychain")
	flags.BoolVar(&o.noBrowser, "no-browser", false, "print addresses instead of opening the browser")

	root.AddCommand(
		&cobra.Command{Use: "ui", Short: "Run with the tray icon and open the local panel", Args: noArgs, RunE: o.runDesktop(agent.UI)},
		&cobra.Command{
			Use:   "background",
			Short: "Run with the tray icon without opening anything (used at login)",
			Args:  noArgs,
			RunE:  o.runDesktop(agent.Background),
		},
		&cobra.Command{
			Use:    "open [k2n-sync://open]",
			Short:  "Open the panel, starting K2N Sync if needed (the site's link runs this)",
			Args:   linkArg,
			Hidden: true,
			RunE:   o.runDesktop(agent.UI),
		},
		autostartCommand(o),
		modeCommand(o, "watch", "Watch for the Kindle without the tray icon or the panel", agent.Watch),
		modeCommand(o, "send", "Check the highlights once and wait for the server", agent.Send),
		modeCommand(o, "pair", "Link this computer again, even if already linked", agent.Pair),
		&cobra.Command{
			Use:   "update",
			Short: "Install a newer stable release, if there is one",
			Args:  noArgs,
			RunE:  o.runUpdate,
		},
		&cobra.Command{
			Use:   "version",
			Short: "Print the version without network access",
			Args:  noArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), buildinfo.Version)
				return err
			},
		},
	)
	return root
}

// linkArg accepts no argument or one k2n-sync: link, as the system passes it.
func linkArg(_ *cobra.Command, args []string) error {
	if len(args) > 1 || len(args) == 1 && !strings.HasPrefix(strings.ToLower(args[0]), "k2n-sync:") {
		return UsageError{fmt.Errorf("expected a k2n-sync: link, got %d arguments", len(args))}
	}
	return nil
}

func modeCommand(o *options, use, short string, mode agent.Mode) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: noArgs, RunE: o.runMode(mode)}
}

func (o *options) runMode(mode agent.Mode) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		a, _, err := o.agent()
		if err != nil {
			return err
		}
		if o.folder != "" {
			if err := a.ChooseFolder(o.folder); err != nil {
				return err
			}
		}
		return a.Run(cmd.Context(), mode, o.fileToken, cmd.OutOrStdout(), o.browser())
	}
}

func (o *options) runUpdate(cmd *cobra.Command, _ []string) error {
	a, _, err := o.agent()
	if err != nil {
		return err
	}
	result, err := a.Update(cmd.Context())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), result)
	return err
}

func (o *options) browser() func(string) {
	if o.noBrowser || o.open == nil {
		return func(string) {}
	}
	return o.open
}

// launch opens address for something the user clicked, even with
// --no-browser.
func (o *options) launch(address string) {
	if o.open != nil {
		o.open(address)
	}
}

// configDir is the private folder for the state and the instance lock.
func configDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", state.ErrConfig
	}
	return filepath.Join(dir, "k2n-sync"), nil
}

func (o *options) agent() (*agent.Agent, *state.Store, error) {
	c, err := deviceapi.New(o.baseURL)
	if err != nil {
		return nil, nil, err
	}
	dir, err := configDir()
	if err != nil {
		return nil, nil, err
	}
	st, err := state.Load(dir, c.BaseURL())
	if err != nil {
		return nil, nil, err
	}
	return agent.New(c, st, libraryURL(c.BaseURL())), st, nil
}

// libraryURL is the library page, where the user resolves what the app
// cannot.
func libraryURL(base string) string { return base + "/en/export" }
