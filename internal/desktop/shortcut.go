package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// The desktop portal's names on the session bus.
const (
	portalDest     = "org.freedesktop.portal.Desktop"
	portalPath     = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalKeys     = "org.freedesktop.portal.GlobalShortcuts"
	portalRequest  = "org.freedesktop.portal.Request"
	portalRegistry = "org.freedesktop.host.portal.Registry"
	quickShortcut  = "quick"
)

// Shortcut is quick entry's key through the GlobalShortcuts portal. The portal
// exports the interface also where nothing stands behind it, so only a key it
// says it bound counts. Binding may open the desktop's own dialog the first
// time: call Bind only from the owner's press, or for a key the owner turned on
// before (U26).
type Shortcut struct {
	Address string             // the bus; "" is the session's
	Press   func(token string) // the key was pressed, with the activation token

	mu   sync.Mutex
	conn *dbus.Conn
}

// Close lets the key go.
func (s *Shortcut) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
}

// Lost is closed when the key's connection ends; nil without a bound key.
func (s *Shortcut) Lost() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return nil
	}
	return s.conn.Context().Done()
}

// keySession is one connection's session with the portal.
type keySession struct {
	conn    *dbus.Conn
	path    dbus.ObjectPath
	signals chan *dbus.Signal
	n       int
}

// ask makes a portal request and waits for its answer.
func (k *keySession) ask(ctx context.Context, method string, args func(opts map[string]dbus.Variant) []any) (map[string]dbus.Variant, error) {
	k.n++
	opts := map[string]dbus.Variant{"handle_token": dbus.MakeVariant(fmt.Sprintf("fyr%d", k.n))}
	var handle dbus.ObjectPath
	if err := k.conn.Object(portalDest, portalPath).CallWithContext(ctx, portalKeys+"."+method, 0, args(opts)...).Store(&handle); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case sig, ok := <-k.signals:
			if !ok {
				return nil, errors.New("the bus connection closed")
			}
			if sig.Name != portalRequest+".Response" || sig.Path != handle || len(sig.Body) != 2 {
				continue
			}
			if code, _ := sig.Body[0].(uint32); code != 0 {
				return nil, fmt.Errorf("%s was refused", method)
			}
			res, _ := sig.Body[1].(map[string]dbus.Variant)
			return res, nil
		}
	}
}

// open makes a session with the portal. It asks for no key, so it opens no
// dialog.
func (s *Shortcut) open(ctx context.Context) (*keySession, error) {
	// A connection of its own: the portal must be told the app's id before any
	// other call on the connection, and GTK makes calls on the shared one.
	var conn *dbus.Conn
	var err error
	if s.Address == "" {
		conn, err = dbus.ConnectSessionBus()
	} else {
		conn, err = dbus.Connect(s.Address)
	}
	if err != nil {
		return nil, err
	}
	k := &keySession{conn: conn, signals: make(chan *dbus.Signal, 16)}
	fail := func(err error) (*keySession, error) { conn.Close(); return nil, err }
	// A portal before 1.20 has no registry, and then knows the app by its unit.
	conn.Object(portalDest, portalPath).CallWithContext(ctx, portalRegistry+".Register", 0, AppID, map[string]dbus.Variant{})
	conn.Signal(k.signals)
	for _, m := range [][]dbus.MatchOption{
		{dbus.WithMatchInterface(portalRequest), dbus.WithMatchMember("Response")},
		{dbus.WithMatchInterface(portalKeys), dbus.WithMatchMember("Activated")},
		{dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, portalDest)},
	} {
		if err := conn.AddMatchSignalContext(ctx, m...); err != nil {
			return fail(err)
		}
	}
	res, err := k.ask(ctx, "CreateSession", func(o map[string]dbus.Variant) []any {
		o["session_handle_token"] = dbus.MakeVariant("fyr")
		return []any{o}
	})
	if err != nil {
		return fail(err)
	}
	// The specification says a string; some backends send an object path.
	switch h := res["session_handle"].Value().(type) {
	case string:
		k.path = dbus.ObjectPath(h)
	case dbus.ObjectPath:
		k.path = h
	}
	if k.path == "" {
		return fail(errors.New("the portal gave no session"))
	}
	return k, nil
}

// Can reports whether the desktop takes shortcuts from apps, without asking
// for one.
func (s *Shortcut) Can(ctx context.Context) bool {
	k, err := s.open(ctx)
	if err != nil {
		return false
	}
	k.conn.Close()
	return true
}

// Bind asks for the key and returns it in the desktop's words.
func (s *Shortcut) Bind(ctx context.Context) (string, error) {
	s.Close()
	k, err := s.open(ctx)
	if err != nil {
		return "", err
	}
	type shortcut struct {
		ID    string
		Props map[string]dbus.Variant
	}
	var bound []shortcut
	res, err := k.ask(ctx, "BindShortcuts", func(o map[string]dbus.Variant) []any {
		return []any{k.path, []shortcut{{quickShortcut, map[string]dbus.Variant{
			"description":       dbus.MakeVariant("Start a thread in Fyr"),
			"preferred_trigger": dbus.MakeVariant("CTRL+ALT+space"),
		}}}, "", o}
	})
	if v, ok := res["shortcuts"]; ok && err == nil {
		err = v.Store(&bound)
	}
	key := ""
	for _, b := range bound {
		if b.ID == quickShortcut {
			d, _ := b.Props["trigger_description"].Value().(string)
			key = strings.TrimSpace(d)
		}
	}
	if err == nil && key == "" {
		err = errors.New("the desktop gave the shortcut no key")
	}
	if err != nil {
		k.conn.Close()
		return "", err
	}
	s.mu.Lock()
	s.conn = k.conn
	s.mu.Unlock()
	go s.hear(k.conn, k.path, k.signals)
	return key, nil
}

func (s *Shortcut) hear(conn *dbus.Conn, session dbus.ObjectPath, signals <-chan *dbus.Signal) {
	for sig := range signals {
		switch {
		case strings.HasSuffix(sig.Name, ".NameOwnerChanged"):
			// The portal went, and the session with it: Lost tells the app.
			conn.Close()
		case sig.Name == portalKeys+".Activated" && len(sig.Body) == 4:
			path, _ := sig.Body[0].(dbus.ObjectPath)
			id, _ := sig.Body[1].(string)
			if path != session || id != quickShortcut {
				continue
			}
			opts, _ := sig.Body[3].(map[string]dbus.Variant)
			token, _ := opts["activation_token"].Value().(string)
			if s.Press != nil {
				s.Press(token)
			}
		}
	}
}

// QuickKey is the switch for quick entry's key in Settings: the page asks over
// the bridge, the choice is kept in the app's prefs.
type QuickKey struct {
	Address string // the bus; "" is the session's
	Desktop string // XDG_CURRENT_DESKTOP
	Press   func(token string)
	Load    func() bool
	Save    func(on bool)

	once sync.Once
	sc   *Shortcut
	op   sync.Mutex // one press at a time

	mu   sync.Mutex
	key  string // the bound key, "" for none
	stop context.CancelFunc
	can  *bool
}

// QuickKeyReply is the bridge's answer: whether the key is on and which it is,
// whether the desktop can give one, and else the line to add and where.
type QuickKeyReply struct {
	On    bool   `json:"on"`
	Key   string `json:"key,omitempty"`
	Can   bool   `json:"can"`
	Where string `json:"where,omitempty"`
	Line  string `json:"line,omitempty"`
}

func (k *QuickKey) shortcut() *Shortcut {
	k.once.Do(func() { k.sc = &Shortcut{Address: k.Address, Press: k.Press} })
	return k.sc
}

func (k *QuickKey) setKey(key string) { k.mu.Lock(); k.key = key; k.mu.Unlock() }

// Start holds the key if the owner turned it on before.
func (k *QuickKey) Start(ctx context.Context) {
	if k.Load() {
		go k.hold(k.begin(ctx), nil)
	}
}

// Stop lets the key go.
func (k *QuickKey) Stop() {
	k.mu.Lock()
	stop := k.stop
	k.stop, k.key = nil, ""
	k.mu.Unlock()
	if stop != nil {
		stop()
	}
	k.shortcut().Close()
}

// begin is the context of a hold that Stop ends. It is made before the hold
// starts, so a Stop right after finds it.
func (k *QuickKey) begin(ctx context.Context) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	k.mu.Lock()
	k.stop = cancel
	k.mu.Unlock()
	return ctx
}

// hold binds the key and binds it again when the portal restarts, until Stop.
// first is told how the first try went.
func (k *QuickKey) hold(ctx context.Context, first chan<- error) {
	pause := time.Second
	for ctx.Err() == nil {
		// Long: the first time the desktop may ask the owner in its own dialog.
		bctx, done := context.WithTimeout(ctx, 5*time.Minute)
		key, err := k.shortcut().Bind(bctx)
		done()
		if ctx.Err() == nil {
			k.setKey(key)
		}
		if first != nil {
			first <- err
			first = nil
			if err != nil {
				return
			}
		}
		if err == nil {
			pause = time.Second
			select {
			case <-ctx.Done():
				return
			case <-k.shortcut().Lost():
				k.setKey("")
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause): // at login the portal may start after the app
		}
		pause = min(pause*2, 5*time.Minute)
	}
}

// Bridge answers the page's quick, quickOn and quickOff; false for another op.
func (k *QuickKey) Bridge(ctx context.Context, msg []byte) (QuickKeyReply, bool) {
	var m struct{ Op string }
	json.Unmarshal(msg, &m)
	switch m.Op {
	case "quick":
	case "quickOn":
		k.op.Lock()
		defer k.op.Unlock()
		k.Stop()
		first := make(chan error, 1)
		go k.hold(k.begin(context.WithoutCancel(ctx)), first)
		k.Save(<-first == nil)
	case "quickOff":
		k.op.Lock()
		defer k.op.Unlock()
		k.Stop()
		k.Save(false)
	default:
		return QuickKeyReply{}, false
	}
	r := QuickKeyReply{On: k.Load()}
	k.mu.Lock()
	r.Key = k.key
	can := k.can
	k.mu.Unlock()
	r.Can = r.Key != ""
	if !r.Can {
		if can == nil || !*can { // a desktop that could not may since have got a portal
			pctx, done := context.WithTimeout(ctx, 3*time.Second)
			c := (&Shortcut{Address: k.Address}).Can(pctx)
			done()
			can = &c
			k.mu.Lock()
			k.can = can
			k.mu.Unlock()
		}
		r.Can = *can
	}
	if !r.Can {
		l := KeyLineFor(k.Desktop)
		r.Where, r.Line = l.Where, l.Line
	}
	return r, true
}
