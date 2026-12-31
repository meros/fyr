package desktop

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeServer is org.freedesktop.Notifications on the test's bus.
type fakeServer struct {
	conn *dbus.Conn
	name string
	caps []string
	mu   sync.Mutex
	got  []string
	last map[string]dbus.Variant
	acts []string
}

func (f *fakeServer) GetServerInformation() (string, string, string, string, *dbus.Error) {
	return f.name, "v", "1", "1.2", nil
}
func (f *fakeServer) GetCapabilities() ([]string, *dbus.Error) { return f.caps, nil }
func (f *fakeServer) Notify(sender dbus.Sender, app string, replaces uint32, icon, summary, body string, actions []string, hints map[string]dbus.Variant, expire int32) (uint32, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, fmt.Sprintf("%s %s %d %s|%s", sender, app, replaces, summary, body))
	f.last, f.acts = hints, actions
	return 7, nil
}
func (f *fakeServer) CloseNotification(id uint32) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, fmt.Sprintf("close %d", id))
	return nil
}

func startServer(t *testing.T, addr string, f *fakeServer) *fakeServer {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	f.conn = c
	c.Export(f, notifyPath, notifyDest)
	if _, err := c.RequestName(notifyDest, dbus.NameFlagReplaceExisting|dbus.NameFlagAllowReplacement); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTheBusScreen(t *testing.T) {
	addr := testBus(t)
	f := startServer(t, addr, &fakeServer{name: "gnome-shell", caps: []string{"actions", "body"}})
	servers, events := make(chan Server, 4), make(chan string, 8)
	b := &BusScreen{Address: addr, Icon: "/i.png",
		Server:  func(s Server) { servers <- s },
		Token:   func(s string) { events <- "token " + s },
		Invoked: func(id uint32, k string) func() { events <- fmt.Sprint("invoked ", id, " ", k); return func() {} },
		Replied: func(id uint32, s string) func() { events <- fmt.Sprint("replied ", id, " ", s); return func() {} },
		Closed:  func(id uint32) { events <- fmt.Sprint("closed ", id) }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatal(err)
	}
	next := func(ch chan string) string {
		select {
		case s := <-ch:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("nothing came")
			return ""
		}
	}
	server := func() Server {
		select {
		case s := <-servers:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no server")
			return Server{}
		}
	}
	if s := server(); s.Name != "gnome-shell" || !s.can("actions") {
		t.Fatalf("%+v", s)
	}
	id, err := b.Post(Note{Summary: "s", Body: "b", Urgency: 1, Replaces: 3, Buttons: []Button{{"default", "Open"}, {"inline-reply", "Reply"}}, Placeholder: "Your answer", Silent: true})
	if err != nil || id != 7 {
		t.Fatal(id, err)
	}
	b.Post(Note{Summary: "s2"})
	b.CloseNote(7)
	f.mu.Lock()
	got := append([]string(nil), f.got...)
	f.mu.Unlock()
	if len(got) != 3 || got[0][len(got[0])-len("Fyr 3 s|b"):] != "Fyr 3 s|b" || got[0][:5] != got[1][:5] || got[2] != "close 7" {
		t.Fatalf("one connection for all of them: %q", got)
	}
	b.Post(Note{Summary: "s", Body: "b", Urgency: 1, Buttons: []Button{{"default", "Open"}, {"inline-reply", "Reply"}}, Placeholder: "Your answer", Silent: true})
	f.mu.Lock()
	if f.last["x-kde-reply-placeholder-text"].Value() != "Your answer" || f.last["suppress-sound"].Value() != true || f.last["desktop-entry"].Value() != AppID || f.last["urgency"].Value() != byte(1) || len(f.acts) != 4 {
		t.Fatalf("%v %v", f.last, f.acts)
	}
	f.mu.Unlock()
	emit := func(m string, a ...any) { f.conn.Emit(notifyPath, notifyDest+"."+m, a...) }
	emit("ActivationToken", uint32(7), "tok")
	emit("ActionInvoked", uint32(7), "answer1")
	emit("NotificationReplied", uint32(7), "yes")
	emit("NotificationClosed", uint32(7), uint32(2))
	// In the order they came: the token before the press that uses it, the press
	// before the close that follows it.
	for _, want := range []string{"token tok", "invoked 7 answer1", "replied 7 yes", "closed 7"} {
		if a := next(events); a != want {
			t.Fatalf("%q, want %q", a, want)
		}
	}
	// Another server takes the name.
	startServer(t, addr, &fakeServer{name: "Plasma", caps: []string{"actions", "inline-reply"}})
	if s := server(); s.Name != "Plasma" || !s.can("inline-reply") {
		t.Fatalf("%+v", s)
	}
}
