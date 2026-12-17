package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/wait"
)

const (
	// deliverySpan bounds one delivery; the server keeps sending after it.
	deliverySpan = 30 * time.Minute
	// holdFor is how long a delivery that needs the site waits before the
	// app asks again on its own.
	holdFor = time.Hour
	// CheckInEvery is how often a running app tells the server it is alive.
	// The site counts an app as running for two of these.
	CheckInEvery = 15 * time.Minute
)

// hold pauses the delivery of one file until a time; text stays on screen
// meanwhile.
type hold struct {
	digest, text string
	until        time.Time
}

// ActionURL is the page where the user resolves the last delivery that
// needed the site, or "" when none did.
func (a *Agent) ActionURL() string {
	url, _ := a.actionURL.Load().(string)
	return url
}

func (a *Agent) notify(title, body string) {
	if a.Notify != nil {
		a.Notify(title, body)
	}
}

func (a *Agent) report(text string) {
	if a.show != nil {
		a.show(text)
	}
}

// deliver sends the uploaded file on to Notion with the same steps as the
// site's Send button, unless it already went or waits for the user on the
// site. It returns the text to show, or "" when there was nothing to do.
func (a *Agent) deliver(ctx context.Context) (string, error) {
	digest, id := a.state.Digest, a.state.ImportID
	if digest == "" || id == "" || a.state.Delivered == digest {
		return "", nil
	}
	if a.hold.digest == digest && time.Now().Before(a.hold.until) {
		return a.hold.text, nil
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, deliverySpan)
	defer cancel()
	var cursor deviceapi.Delivery
	for {
		d, err := a.api.Deliver(ctx, a.token, id, digest, cursor)
		if parent.Err() == nil && ctx.Err() != nil {
			// Still sending: the server goes on without the app.
			a.hold = hold{digest, "Still sending to Notion.", time.Now().Add(10 * time.Minute)}
			return a.hold.text, nil
		}
		if errors.Is(err, deviceapi.ErrImportGone) {
			next := a.state.Settings
			next.Digest, next.ImportID = "", ""
			a.last = nil
			if err := a.state.Save(next); err != nil {
				return "", err
			}
			return deviceapi.ErrImportGone.Error() + "…", nil
		}
		if err != nil {
			return "", err
		}
		switch d.Status {
		case "preparing":
			cursor = d
			a.report("Preparing your highlights for Notion…")
			continue
		case "sending":
			cursor = deviceapi.Delivery{}
			if a.announced != digest {
				a.announced = digest
				a.notify("Syncing your Kindle", "Sending your highlights to Notion…")
			}
			text := "Sending to Notion…"
			if d.Total > 0 {
				text = fmt.Sprintf("Sending to Notion… %d%%", min(100, d.Completed*100/d.Total))
			}
			a.report(text)
			// A deadline or cancellation shows up in the next call.
			_ = wait.Sleep(ctx, a.poll)
			continue
		case "sent", "up_to_date":
			next := a.state.Settings
			next.Delivered = digest
			if err := a.state.Save(next); err != nil {
				return "", err
			}
			a.actionURL.Store("")
			if d.Status == "up_to_date" || d.Highlights == 0 {
				const text = "Notion is up to date."
				if a.announced == digest {
					a.notify("Highlights in Notion", text)
				}
				return text, nil
			}
			text := fmt.Sprintf("Sent %s from %s to Notion.", count(d.Highlights, "highlight"), count(d.Books, "book"))
			a.notify("Highlights in Notion", text)
			return text, nil
		default:
			a.actionURL.Store(d.URL)
			text := actionText(d.Reason)
			a.notify("Kindle2Notion needs you", text)
			if d.URL != "" {
				text += " • " + d.URL
			}
			a.hold = hold{digest, text, time.Now().Add(holdFor)}
			return text, nil
		}
	}
}

// actionText explains what to do on the site for a delivery that stopped.
func actionText(reason string) string {
	switch reason {
	case "notion_not_connected":
		return "Connect Notion on Kindle2Notion to send your highlights."
	case "notion_setup":
		return "Your Notion connection needs attention on Kindle2Notion."
	case "review":
		return "Some books need a quick review on Kindle2Notion before sending."
	case "payment":
		return "Sending these highlights needs an active plan on Kindle2Notion."
	case "paused":
		return "Sending to Notion is paused on Kindle2Notion."
	default:
		return "Sending to Notion failed. See Kindle2Notion for details."
	}
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
