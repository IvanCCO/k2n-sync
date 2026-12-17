package cli

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/IvanCCO/k2n-sync/internal/agent"
	"github.com/IvanCCO/k2n-sync/internal/desktop"
	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/instance"
	"github.com/IvanCCO/k2n-sync/internal/notify"
	"github.com/IvanCCO/k2n-sync/internal/state"
	"github.com/IvanCCO/k2n-sync/internal/tray"
)

// runDesktop runs mode (UI or Background) with the tray icon and desktop
// notifications. Only one copy runs per user: another start opens the
// running copy's panel (UI) or does nothing (Background).
func (o *options) runDesktop(mode agent.Mode) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		dir, err := configDir()
		if err != nil {
			return err
		}
		lock, err := instance.Acquire(dir)
		if errors.Is(err, instance.ErrRunning) {
			if mode == agent.Background {
				return nil
			}
			address, err := instance.Address(cmd.Context(), dir, 5*time.Second)
			if err != nil {
				return err
			}
			o.launch(address)
			return nil
		}
		if err != nil {
			return state.ErrConfig
		}
		defer lock.Release()

		a, st, err := o.agent()
		if err != nil {
			return err
		}
		if o.folder != "" {
			if err := a.ChooseFolder(o.folder); err != nil {
				return err
			}
		}
		notes := notify.New()
		defer notes.Close(5 * time.Second)
		a.Notify = notes.Show
		var panel atomic.Value
		a.OnPanel = func(address string) {
			panel.Store(address)
			_ = lock.Publish(address)
		}
		exe, exeErr := desktop.Executable()
		if exeErr == nil {
			// Every start, so the link follows the binary if it moved.
			_ = desktop.RegisterScheme(exe)
		}
		// Start at login is on by default, once: turning it off sticks.
		autostartOnce := func() {
			if st.Autostart || exeErr != nil || desktop.EnableAutostart(exe) != nil {
				return
			}
			next := st.Settings
			next.Autostart = true
			if st.Save(next) == nil {
				a.Notify("K2N Sync starts with your computer",
					"It sends new highlights whenever you connect your Kindle. You can turn this off in its menu.")
			}
		}
		a.OnLinked = autostartOnce

		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()
		c, err := deviceapi.New(o.baseURL)
		if err != nil {
			return err
		}
		library := libraryURL(c.BaseURL())
		var runErr error
		tray.Run(tray.Menu{
			SendNow: func() { a.SendNow() },
			OpenPanel: func() {
				if address, _ := panel.Load().(string); address != "" {
					o.launch(address)
				}
			},
			OpenLibrary: func() { o.launch(library) },
			Quit:        cancel,
			Autostart: func(on bool) error {
				if !on {
					return desktop.DisableAutostart()
				}
				if exeErr != nil {
					return exeErr
				}
				return desktop.EnableAutostart(exe)
			},
			AutostartOn: desktop.AutostartEnabled,
		}, func(t *tray.Tray) {
			a.OnStatus = t.SetStatus
			if st.Paired {
				autostartOnce()
			}
			runErr = a.Run(ctx, mode, o.fileToken, cmd.OutOrStdout(), o.browser())
		})
		if errors.Is(runErr, deviceapi.ErrExpired) {
			a.Notify("Linking stopped", "The code was denied or expired. Open K2N Sync again to get a new one.")
			return nil
		}
		if errors.Is(runErr, agent.ErrNotLinked) {
			a.Notify("K2N Sync is not linked", "Open K2N Sync to link this computer to Kindle2Notion.")
			return nil
		}
		if ctx.Err() != nil && errors.Is(runErr, context.Canceled) {
			return nil
		}
		return runErr
	}
}

func autostartCommand(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:       "autostart on|off|status",
		Short:     "Start K2N Sync in the background at login, or stop doing so",
		ValidArgs: []string{"on", "off", "status"},
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs)(cmd, args); err != nil {
				return UsageError{err}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if args[0] == "status" {
				if desktop.AutostartEnabled() {
					_, err := fmt.Fprintln(out, "on")
					return err
				}
				_, err := fmt.Fprintln(out, "off")
				return err
			}
			_, st, err := o.agent()
			if err != nil {
				return err
			}
			if args[0] == "on" {
				exe, err := desktop.Executable()
				if err != nil {
					return err
				}
				err = desktop.EnableAutostart(exe)
			} else {
				err = desktop.DisableAutostart()
			}
			if err != nil {
				return err
			}
			// The user chose: the app never turns it back on by itself.
			next := st.Settings
			next.Autostart = true
			if err := st.Save(next); err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, "Start at login is "+args[0]+".")
			return err
		},
	}
	return cmd
}
