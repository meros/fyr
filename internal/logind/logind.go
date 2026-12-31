// Package logind hears systemd-logind on the system bus (V0.sleep-hold):
// the host about to sleep and awake again (Manager.PrepareForSleep), and
// whether the owner's graphical session is locked (Session.LockedHint).
//
// It holds a delay inhibitor for sleep, so Handler.Sleep runs to its end
// before the host sleeps: logind waits for the inhibitor to be let go, at
// most InhibitDelayMaxSec (5 s by default). The inhibitor is taken again at
// each wake. A host without logind, or whose bus refuses the inhibitor,
// gets an error from Watch and nothing else changes.
package logind

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/godbus/dbus/v5"
)

// The login manager's names on the bus.
const (
	Dest       = "org.freedesktop.login1"
	Path       = dbus.ObjectPath("/org/freedesktop/login1")
	Manager    = "org.freedesktop.login1.Manager"
	userIface  = "org.freedesktop.login1.User"
	Session    = "org.freedesktop.login1.Session"
	propsIface = "org.freedesktop.DBus.Properties"
)

// Handler hears the host. Each func is optional.
type Handler struct {
	// Sleep runs before the host sleeps, inside logind's delay: it must
	// return within a few seconds. The inhibitor is let go when it returns.
	Sleep func()
	// Resume runs when the host is awake again.
	Resume func()
	// Lock hears the owner's session: known false when the user has no
	// graphical session to read (a server, a session that ended).
	Lock func(locked, known bool)
	// Logf logs; nil is silent.
	Logf func(format string, args ...any)
}

// Watcher is one connection's watch. Make it with Watch.
type Watcher struct {
	conn    *dbus.Conn
	h       Handler
	inhibit *os.File
	session dbus.ObjectPath // the user's display session, "" for none
}

// Watch takes the inhibitor, reads the session's lock and calls h until
// ctx ends or the connection closes. Without h.Sleep it takes none. conn is the system bus
// (dbus.ConnectSystemBus); tests give a private one.
func Watch(ctx context.Context, conn *dbus.Conn, h Handler) error {
	w := &Watcher{conn: conn, h: h}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(Manager), dbus.WithMatchMember("PrepareForSleep"), dbus.WithMatchObjectPath(Path)); err != nil {
		return fmt.Errorf("logind: match PrepareForSleep: %w", err)
	}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(propsIface), dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchSender(Dest)); err != nil {
		return fmt.Errorf("logind: match PropertiesChanged: %w", err)
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	defer conn.RemoveSignal(ch)
	// One that only hears the lock (the Linux app) does not hold a sleep up.
	if h.Sleep != nil {
		if err := w.take(); err != nil {
			return err
		}
		defer w.release()
	}
	w.readSession()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case s, ok := <-ch:
			if !ok {
				return errors.New("logind: the bus connection closed")
			}
			w.signal(s)
		}
	}
}

func (w *Watcher) logf(format string, args ...any) {
	if w.h.Logf != nil {
		w.h.Logf(format, args...)
	}
}

// take holds a delay inhibitor for sleep.
func (w *Watcher) take() error {
	var fd dbus.UnixFD
	err := w.conn.Object(Dest, Path).Call(Manager+".Inhibit", 0, "sleep", "Fyr", "Freezes the agents' heavy jobs before the sleep", "delay").Store(&fd)
	if err != nil {
		return fmt.Errorf("logind: inhibit: %w", err)
	}
	w.inhibit = os.NewFile(uintptr(fd), "logind-inhibit")
	return nil
}

func (w *Watcher) release() {
	if w.inhibit != nil {
		w.inhibit.Close()
		w.inhibit = nil
	}
}

func (w *Watcher) signal(s *dbus.Signal) {
	switch s.Name {
	case Manager + ".PrepareForSleep":
		going, _ := firstBool(s.Body)
		if going {
			w.logf("logind: the host goes to sleep")
			if w.h.Sleep != nil {
				w.h.Sleep()
			}
			w.release() // logind sleeps once every delay inhibitor is let go
			return
		}
		w.logf("logind: the host woke")
		if w.inhibit == nil && w.h.Sleep != nil {
			if err := w.take(); err != nil {
				w.logf("%v: the next sleep freezes nothing first", err)
			}
		}
		if w.h.Resume != nil {
			w.h.Resume()
		}
		w.readSession() // the display session may have changed meanwhile
	case propsIface + ".PropertiesChanged":
		if w.session == "" || s.Path != w.session || len(s.Body) < 2 {
			return
		}
		if iface, _ := s.Body[0].(string); iface != Session {
			return
		}
		changed, _ := s.Body[1].(map[string]dbus.Variant)
		if v, ok := changed["LockedHint"]; ok {
			if b, ok := v.Value().(bool); ok && w.h.Lock != nil {
				w.h.Lock(b, true)
			}
		}
	}
}

// readSession finds the user's display session and tells its lock.
func (w *Watcher) readSession() {
	w.session = ""
	var user dbus.ObjectPath
	if err := w.conn.Object(Dest, Path).Call(Manager+".GetUser", 0, uint32(os.Getuid())).Store(&user); err != nil {
		w.tellNone("no user in logind: %v", err)
		return
	}
	v, err := w.conn.Object(Dest, user).GetProperty(userIface + ".Display")
	if err != nil {
		w.tellNone("no display session: %v", err)
		return
	}
	// Display is (so): the session's id and path; "/" for none.
	var disp []any
	switch x := v.Value().(type) {
	case []any:
		disp = x
	}
	if len(disp) < 2 {
		w.tellNone("no display session")
		return
	}
	p, _ := disp[1].(dbus.ObjectPath)
	if p == "" || p == "/" {
		w.tellNone("no display session")
		return
	}
	lv, err := w.conn.Object(Dest, p).GetProperty(Session + ".LockedHint")
	if err != nil {
		w.tellNone("session %s: %v", p, err)
		return
	}
	w.session = p
	if b, ok := lv.Value().(bool); ok && w.h.Lock != nil {
		w.h.Lock(b, true)
	}
}

func (w *Watcher) tellNone(format string, args ...any) {
	w.logf("logind: "+format+"; the lock counts as open", args...)
	if w.h.Lock != nil {
		w.h.Lock(false, false)
	}
}

func firstBool(body []any) (bool, bool) {
	if len(body) == 0 {
		return false, false
	}
	b, ok := body[0].(bool)
	return b, ok
}
