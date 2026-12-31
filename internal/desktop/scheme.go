package desktop

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

// PrefersDark reads the desktop's colour scheme from the portal, as Chromium
// does for the window. False when the desktop does not say.
func PrefersDark() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var v dbus.Variant
	if conn.Object(portalDest, portalPath).CallWithContext(ctx, "org.freedesktop.portal.Settings.Read", 0, "org.freedesktop.appearance", "color-scheme").Store(&v) != nil {
		return false
	}
	for { // Read wraps the value once more
		in, ok := v.Value().(dbus.Variant)
		if !ok {
			break
		}
		v = in
	}
	n, _ := v.Value().(uint32)
	return n == 1
}
