//go:build !linux && !darwin && !windows

package notify

import "context"

type sender struct{}

func (sender) send(context.Context, string, string) error { return nil }
