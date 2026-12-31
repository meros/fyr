package desktop

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	notifyDest = "org.freedesktop.Notifications"
	notifyPath = dbus.ObjectPath("/org/freedesktop/Notifications")
	busWait    = 5 * time.Second
)

// BusScreen is the desktop's notification server on the session bus, over one
// connection for the app's lifetime: GNOME removes an app's notifications when
// their sender goes.
type BusScreen struct {
	Address string // the bus; "" is the session's
	Icon    string // a path or an icon's name

	Server func(Server)       // which server it is: at the start, and when another takes over
	Token  func(token string) // Wayland gives focus only with a press's token; it comes before the press
	// Invoked and Replied take a press; the func they return may take long.
	Invoked func(id uint32, key string) func()
	Replied func(id uint32, text string) func()
	Closed  func(id uint32)

	conn *dbus.Conn
}

// Start connects and hears the server until ctx ends.
func (b *BusScreen) Start(ctx context.Context) error {
	var err error
	if b.Address == "" {
		b.conn, err = dbus.ConnectSessionBus()
	} else {
		b.conn, err = dbus.Connect(b.Address)
	}
	if err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 64)
	b.conn.Signal(signals)
	for _, m := range [][]dbus.MatchOption{
		{dbus.WithMatchInterface(notifyDest), dbus.WithMatchObjectPath(notifyPath)},
		{dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, notifyDest)},
	} {
		if err := b.conn.AddMatchSignal(m...); err != nil {
			b.conn.Close()
			return err
		}
	}
	b.ask()
	go func() {
		<-ctx.Done()
		b.conn.Close()
	}()
	go func() {
		for s := range signals {
			b.signal(s)
		}
	}()
	return nil
}

func (b *BusScreen) signal(s *dbus.Signal) {
	if s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
		if len(s.Body) == 3 && s.Body[2] != "" {
			b.ask()
		}
		return
	}
	if len(s.Body) < 2 {
		return
	}
	id, ok := s.Body[0].(uint32)
	if !ok {
		return
	}
	text, _ := s.Body[1].(string)
	// In order; only what waits for fyrd has a goroutine of its own.
	switch s.Name {
	case notifyDest + ".ActivationToken":
		b.Token(text)
	case notifyDest + ".ActionInvoked":
		go b.Invoked(id, text)()
	case notifyDest + ".NotificationReplied":
		go b.Replied(id, text)()
	case notifyDest + ".NotificationClosed":
		b.Closed(id)
	}
}

func (b *BusScreen) call(method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), busWait)
	defer cancel()
	if b.conn == nil {
		return &dbus.Call{Err: dbus.ErrClosed}
	}
	return b.conn.Object(notifyDest, notifyPath).CallWithContext(ctx, notifyDest+"."+method, 0, args...)
}

// ask reads what the server is and can do. One that does not answer counts as
// one that shows text only.
func (b *BusScreen) ask() {
	var s Server
	var vendor, version, spec string
	b.call("GetServerInformation").Store(&s.Name, &vendor, &version, &spec)
	b.call("GetCapabilities").Store(&s.Caps)
	b.Server(s)
}

// Post shows n and returns its id.
func (b *BusScreen) Post(n Note) (uint32, error) {
	actions := []string{}
	for _, a := range n.Buttons {
		actions = append(actions, a.Key, a.Label)
	}
	hints := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant(AppID),
		"urgency":       dbus.MakeVariant(n.Urgency),
	}
	if n.Placeholder != "" {
		hints["x-kde-reply-placeholder-text"] = dbus.MakeVariant(n.Placeholder)
	}
	if n.Silent {
		hints["suppress-sound"] = dbus.MakeVariant(true)
	}
	var id uint32
	err := b.call("Notify", "Fyr", n.Replaces, b.Icon, n.Summary, n.Body, actions, hints, int32(-1)).Store(&id)
	return id, err
}

// CloseNote closes notification id.
func (b *BusScreen) CloseNote(id uint32) { b.call("CloseNotification", id) }
