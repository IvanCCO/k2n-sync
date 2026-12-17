package notify

import (
	"context"

	"github.com/godbus/dbus/v5"
)

// sender talks to org.freedesktop.Notifications and replaces its previous
// notification, so "syncing" turns into "sent" instead of piling up.
type sender struct{ last uint32 }

func (s *sender) send(ctx context.Context, title, body string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	var id uint32
	err = obj.CallWithContext(ctx, "org.freedesktop.Notifications.Notify", 0,
		"K2N Sync", s.last, "", title, body, []string{}, map[string]dbus.Variant{}, int32(-1)).Store(&id)
	if err == nil {
		s.last = id
	}
	return err
}
