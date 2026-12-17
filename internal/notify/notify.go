// Package notify shows desktop notifications: the system notification
// center on macOS, toasts on Windows and the freedesktop notification
// service on Linux. Failures are silent; notifications are a courtesy.
package notify

import (
	"context"
	"time"
)

// Notifier shows notifications one at a time, in order, without blocking
// the caller.
type Notifier struct {
	queue chan message
	done  chan struct{}
}

type message struct{ title, body string }

// New starts a notifier. It lives as long as the process.
func New() *Notifier {
	n := &Notifier{queue: make(chan message, 8), done: make(chan struct{})}
	go n.run()
	return n
}

// Show queues a notification. When the queue is full it is dropped.
func (n *Notifier) Show(title, body string) {
	select {
	case n.queue <- message{title, body}:
	default:
	}
}

// Close shows what is queued, waiting up to wait, and stops the notifier.
// Show must not be called after Close.
func (n *Notifier) Close(wait time.Duration) {
	close(n.queue)
	select {
	case <-n.done:
	case <-time.After(wait):
	}
}

func (n *Notifier) run() {
	defer close(n.done)
	var s sender
	for m := range n.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = s.send(ctx, m.title, m.body)
		cancel()
	}
}
