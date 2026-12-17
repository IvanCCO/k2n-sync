package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/IvanCCO/k2n-sync/internal/buildinfo"
	"github.com/IvanCCO/k2n-sync/internal/selfupdate"
)

// Update installs a newer release over the running executable. The stored
// token, if any, only labels the update events.
func (a *Agent) Update(ctx context.Context) (string, error) {
	if a.state.Paired {
		a.token, _ = a.state.Token(ctx)
	}
	return a.update(ctx)
}

func (a *Agent) update(ctx context.Context) (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", selfupdate.ErrInstall
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", selfupdate.ErrInstall
	}
	r, err := a.api.Latest(ctx)
	if err != nil {
		return "", err
	}
	available, err := selfupdate.Newer(r.Version, buildinfo.Version)
	if err != nil {
		return "", err
	}
	if !available {
		return "Already on the latest version.", nil
	}
	if r.URL == "" {
		return "", errors.New("no build for this platform")
	}
	if err = selfupdate.Install(ctx, a.api, r, path, selfupdate.CheckBinary); err != nil {
		a.api.Event(ctx, a.token, "update_failed", "install_failed")
		return "", err
	}
	a.api.Event(ctx, a.token, "update_installed", "")
	return fmt.Sprintf("Version %s installed. Restart k2n-sync.", r.Version), nil
}
