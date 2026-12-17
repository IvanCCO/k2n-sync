// Package wait pauses work while honoring context cancellation.
package wait

import (
	"context"
	"time"
)

// Sleep waits for d, or returns ctx.Err() if ctx is done first.
func Sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
