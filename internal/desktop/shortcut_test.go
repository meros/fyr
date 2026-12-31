package desktop

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// testBus starts a private dbus-daemon and returns its address.
func testBus(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon on PATH")
	}
	dir := t.TempDir()
	conf, sock := filepath.Join(dir, "bus.conf"), filepath.Join(dir, "bus")
	os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:path=`+sock+`</listen><auth>EXTERNAL</auth>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`), 0o600)
	cmd := exec.Command(bin, "--config-file="+conf, "--nofork", "--print-address=1")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon address: %v", err)
	}
	return strings.TrimSpace(line)
}

// fakePortal is org.freedesktop.portal.Desktop with GlobalShortcuts.
type fakePortal struct {
	conn    *dbus.Conn
	mu      sync.Mutex
	app     string
	calls   []string
	trigger string // what the desktop bound; "" binds nothing
	refuse  bool   // no backend behind the interface
}

func (p *fakePortal) note(s string) { p.mu.Lock(); p.calls = append(p.calls, s); p.mu.Unlock() }

func (p *fakePortal) log() (calls, app string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.calls, ";"), p.app
}

func (p *fakePortal) Register(app string, _ map[string]dbus.Variant) *dbus.Error {
	p.note("register")
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return nil
}

func (p *fakePortal) respond(sender dbus.Sender, opts map[string]dbus.Variant, results map[string]dbus.Variant) dbus.ObjectPath {
	tok, _ := opts["handle_token"].Value().(string)
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_") + "/" + tok)
	p.conn.Emit(path, "org.freedesktop.portal.Request.Response", uint32(0), results) // before the reply, as a fast portal does
	return path
}

func (p *fakePortal) CreateSession(sender dbus.Sender, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	p.note("session")
	if _, app := p.log(); p.refuse || app == "" {
		return "", dbus.NewError("org.freedesktop.portal.Error.NotAllowed", []any{"An app id is required"})
	}
	return p.respond(sender, opts, map[string]dbus.Variant{"session_handle": dbus.MakeVariant("/session/1")}), nil
}

type shortcutArg struct {
	ID    string
	Props map[string]dbus.Variant
}

func (p *fakePortal) BindShortcuts(sender dbus.Sender, session dbus.ObjectPath, list []shortcutArg, parent string, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	p.note("bind " + list[0].ID + " " + list[0].Props["preferred_trigger"].Value().(string))
	var out []shortcutArg
	if p.trigger != "" {
		out = append(out, shortcutArg{list[0].ID, map[string]dbus.Variant{"trigger_description": dbus.MakeVariant(p.trigger)}})
	}
	return p.respond(sender, opts, map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(out)}), nil
}

func startPortal(t *testing.T, addr string, p *fakePortal) {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	p.conn = c
	for _, i := range []string{"org.freedesktop.host.portal.Registry", "org.freedesktop.portal.GlobalShortcuts"} {
		if err := c.Export(p, portalPath, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.RequestName(portalDest, 0); err != nil {
		t.Fatal(err)
	}
}

func TestShortcutBindsThroughThePortal(t *testing.T) {
	addr := testBus(t)
	p := &fakePortal{trigger: "Ctrl+Alt+Space"}
	startPortal(t, addr, p)
	press := make(chan string, 1)
	s := &Shortcut{Address: addr, Press: func(tok string) { press <- tok }}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key, err := s.Bind(ctx)
	if err != nil || key != "Ctrl+Alt+Space" {
		t.Fatalf("bind %q %v", key, err)
	}
	if got, app := p.log(); got != "register;session;bind quick CTRL+ALT+space" || app != AppID {
		t.Fatalf("the app names itself first: %s as %s", got, app)
	}
	emit := func(session, id string) {
		p.conn.Emit(portalPath, "org.freedesktop.portal.GlobalShortcuts.Activated", dbus.ObjectPath(session), id, uint64(1),
			map[string]dbus.Variant{"activation_token": dbus.MakeVariant("tok")})
	}
	emit("/session/other", "quick")
	emit("/session/1", "other")
	emit("/session/1", "quick")
	select {
	case tok := <-press:
		if tok != "tok" {
			t.Fatalf("token %q", tok)
		}
	case <-ctx.Done():
		t.Fatal("no press")
	}
	select {
	case <-press:
		t.Fatal("another session's or another shortcut's press counted")
	case <-time.After(50 * time.Millisecond):
	}
}

// An exported interface proves nothing: only a bound key counts.
func TestShortcutWithoutABoundKeyIsNone(t *testing.T) {
	for name, p := range map[string]*fakePortal{"no backend": {refuse: true}, "nothing bound": {}} {
		t.Run(name, func(t *testing.T) {
			addr := testBus(t)
			startPortal(t, addr, p)
			s := &Shortcut{Address: addr}
			defer s.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if key, err := s.Bind(ctx); err == nil {
				t.Fatalf("bound %q", key)
			}
		})
	}
	s := &Shortcut{Address: testBus(t)} // no portal at all
	defer s.Close()
	if _, err := s.Bind(context.Background()); err == nil {
		t.Fatal("no portal")
	}
}

// The switch in Settings: the probe asks for no key (a desktop may open its
// own dialog for that), a key binds at the owner's press, and a start holds
// only a key that was turned on.
func TestQuickKeyBindsOnlyAtTheOwnersPress(t *testing.T) {
	addr := testBus(t)
	p := &fakePortal{trigger: "Ctrl+Alt+Space"}
	startPortal(t, addr, p)
	calls := func() string { c, _ := p.log(); return c }
	var on bool
	k := &QuickKey{Address: addr, Desktop: "sway", Load: func() bool { return on }, Save: func(v bool) { on = v }}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	k.Start(ctx)
	r, ok := k.Bridge(ctx, []byte(`{"op":"quick"}`))
	if !ok || r.On || !r.Can || r.Line != "" {
		t.Fatalf("status %+v", r)
	}
	if strings.Contains(calls(), "bind") {
		t.Fatalf("bound without a press: %s", calls())
	}
	if r, _ = k.Bridge(ctx, []byte(`{"op":"quickOn"}`)); !r.On || r.Key != "Ctrl+Alt+Space" || !on {
		t.Fatalf("on %+v", r)
	}
	if r, _ = k.Bridge(ctx, []byte(`{"op":"quickOff"}`)); r.On || on {
		t.Fatalf("off %+v", r)
	}
	if _, ok := k.Bridge(ctx, []byte(`{"op":"status"}`)); ok {
		t.Fatal("another op is not the key's")
	}
	// The next start holds the key again.
	on = true
	k2 := &QuickKey{Address: addr, Load: func() bool { return on }, Save: func(v bool) { on = v }}
	k2.Start(ctx)
	defer k2.Stop()
	for r, _ = k2.Bridge(ctx, []byte(`{"op":"quick"}`)); r.Key == "" && ctx.Err() == nil; r, _ = k2.Bridge(ctx, []byte(`{"op":"quick"}`)) {
		time.Sleep(5 * time.Millisecond)
	}
	if !r.On || r.Key == "" {
		t.Fatalf("after a start %+v", r)
	}
}

func TestQuickKeyShowsTheLineWhereTheDesktopHasNone(t *testing.T) {
	addr := testBus(t)
	startPortal(t, addr, &fakePortal{refuse: true})
	var on bool
	k := &QuickKey{Address: addr, Desktop: "sway", Load: func() bool { return on }, Save: func(v bool) { on = v }}
	for _, op := range []string{"quick", "quickOn"} {
		r, _ := k.Bridge(context.Background(), []byte(`{"op":"`+op+`"}`))
		if r.On || on || r.Can || !strings.HasPrefix(r.Line, "bindsym ") {
			t.Fatalf("%s: %+v", op, r)
		}
	}
}
