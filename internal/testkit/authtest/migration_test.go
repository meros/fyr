package authtest_test

// Decision 0030 Part 4.4, Part 5 and Amendment 2: the owner is never locked
// out. The test starts from authtest.Live, an install updated straight from
// observe mode, and applies the later state changes in order. After every step
// the same checks run: the old cookies, the phone through Serve, the desktop
// app, fyr open and the hosts it follows. A change that breaks it is not done.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/desktop"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/testkit/authtest"
)

// step is one change to the live install. The first changes nothing: it is
// the update itself.
type step struct {
	name  string
	apply func(t *testing.T, l *authtest.Live)
}

// migMac is the Mac the second step pairs, which the later steps use.
var migMac *authtest.Mac

var steps = []step{
	// V0.observe-gone: the build that removes observe mode starts on an install
	// that stored observe for both ways in and still names the old link in its
	// config. Sign-in is required at once; the stored modes mean nothing; fyr auth
	// observe says what to do instead; the old static host is not followed.
	{"updated straight from observe", func(t *testing.T, l *authtest.Live) {
		if r, err := l.Laptop.Get("/api/front/state", ""); err != nil || r.Status != 401 {
			t.Fatalf("a browser with no session: %v %d (want 401)", err, r.Status)
		}
		if out, err := l.Laptop.Fyr("auth", "status"); err != nil || !strings.Contains(out, "always required") || strings.Contains(out, "observe") {
			t.Fatalf("fyr auth status: %v\n%s", err, out)
		}
		if out, err := l.Laptop.Fyr("auth", "observe"); err == nil || !strings.Contains(out, "fyr open") {
			t.Fatalf("fyr auth observe: %v\n%s", err, out)
		}
		if hosts := hostsOf(l); len(hosts) != 1 || !hosts["laptop"] {
			t.Fatalf("the front follows %v: want its own host only (the static host is the old link)", hosts)
		}
	}},
	// The laptop restarts with a peer port, and the owner's Mac (the same tailnet
	// user, Serve up on both) pairs with it by condition 1 with no press. The
	// laptop's front follows the Mac over the peer link, and the Mac's host serves
	// the laptop's old sessions: the roster brought them (checks run after the step).
	{"a peer port; the Mac pairs by condition 1", func(t *testing.T, l *authtest.Live) {
		mac, err := l.EnablePeers()
		if err != nil {
			t.Fatal(err)
		}
		migMac = mac
		if _, err := l.Laptop.WaitRoster(30*time.Second, func(r *authtest.Roster) bool { return strings.Contains(strings.Join(r.Others(), ","), "mac") }); err != nil {
			t.Fatal(err)
		}
		if _, err := mac.Fyrd.WaitRoster(30*time.Second, func(r *authtest.Roster) bool { return strings.Contains(strings.Join(r.Others(), ","), "laptop") }); err != nil {
			t.Fatal(err)
		}
		if hosts, err := l.WaitHostsOnline(l.Local, 30*time.Second, "laptop", "mac"); err != nil || !hosts["mac"] {
			t.Fatalf("the front follows %v (%v): want laptop and mac\n%s", hosts, err, l.Laptop.Log())
		}
	}},
	// The owner's invite. A tagged install (home-server) cannot pair by itself;
	// `fyr pair` on the laptop opens an invite, the box joins with it, the Mac
	// learns the box by vouching. Pairing only adds (checks run after the step).
	{"a tagged install joins by invite", func(t *testing.T, l *authtest.Live) {
		box, err := l.AddTaggedInstall(migMac)
		if err != nil {
			t.Fatal(err)
		}
		out, err := l.Laptop.Fyr("pair")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		var code string
		for _, f := range strings.Fields(out) {
			if strings.HasPrefix(f, "fyr1-") {
				code = f
			}
		}
		if out, err := box.Fyrd.Fyr("pair", code, "-addr", "127.0.0.1:"+strconv.Itoa(selfPort(t, l))); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for name, f := range map[string]*authtest.Fyrd{"laptop": l.Laptop, "mac": migMac.Fyrd} {
			if _, err := f.WaitRoster(30*time.Second, func(r *authtest.Roster) bool { return strings.Contains(strings.Join(r.Others(), ","), "box") }); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if hosts, err := l.WaitHostsOnline(l.Local, 30*time.Second, "laptop", "mac", "box"); err != nil || !hosts["box"] {
			t.Fatalf("the front follows %v (%v)\n%s", hosts, err, l.Laptop.Log())
		}
	}},
	// Removal and rotation. The owner removes the box (a lost server): the laptop's
	// front stops following it and the Mac learns it. The Mac rotates its key and
	// restarts: the laptop follows the new key (checks run after the step).
	{"remove and rotate", func(t *testing.T, l *authtest.Live) {
		r, err := l.Laptop.Roster()
		if err != nil {
			t.Fatal(err)
		}
		var boxID string
		for _, m := range r.Members {
			if m.Name == "box" {
				boxID = m.ID
			}
		}
		if out, err := l.Laptop.Fyr("host", "remove", boxID); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		end := time.Now().Add(30 * time.Second)
		for hostsOf(l)["box"] {
			if time.Now().After(end) {
				t.Fatalf("the front still follows the removed box: %v", hostsOf(l))
			}
			time.Sleep(50 * time.Millisecond)
		}
		if _, err := migMac.Fyrd.WaitRoster(30*time.Second, func(r *authtest.Roster) bool { return !strings.Contains(strings.Join(r.Others(), ","), "box") }); err != nil {
			t.Fatalf("the Mac did not learn the removal: %v", err)
		}
		out, err := migMac.Fyrd.Fyr("rotate-key")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if !migMac.Fyrd.WaitExit(20 * time.Second) {
			t.Fatal("the Mac did not restart")
		}
		if err := migMac.Fyrd.Restart(); err != nil {
			t.Fatal(err)
		}
		if hosts, err := l.WaitHostsOnline(l.Local, 30*time.Second, "laptop", "mac"); err != nil || !hosts["mac"] {
			t.Fatalf("the front does not follow the Mac on its new key: %v %v\n%s", hosts, err, l.Laptop.Log())
		}
	}},
	// Two-way links. The owner's tailnet policy lets the laptop reach the Mac and
	// not the Mac reach the laptop: the Mac's dials to the laptop's peer port go
	// into a black hole, and the Mac restarts. The laptop's front still follows
	// the Mac, and the Mac's front sees the laptop, over the one link the laptop
	// opened (checks run after the step).
	{"the Mac cannot dial the laptop; one link carries both ways", func(t *testing.T, l *authtest.Live) {
		if err := l.BlockDial("mac", l.Self.Name, selfPort(t, l)); err != nil {
			t.Fatal(err)
		}
		// the Mac's peer port is fixed (EnablePeers), as a real install's: the laptop's
		// roster still has it right after the restart
		if err := migMac.Fyrd.Restart(); err != nil {
			t.Fatal(err)
		}
		link, err := migMac.Fyrd.OwnerOnce()
		if err != nil {
			t.Fatal(err)
		}
		macCookie, err := authtest.Redeem(migMac.Fyrd.URL(), link)
		if err != nil {
			t.Fatal(err)
		}
		end := time.Now().Add(30 * time.Second)
		var ml authtest.LinkOf
		for {
			if x, ok := authtest.HostLink(migMac.Fyrd, macCookie, "laptop"); ok && x.State == "up" {
				ml = x
				break
			}
			if time.Now().After(end) {
				rr, _ := migMac.Fyrd.Get("/api/front/state", macCookie)
				t.Fatalf("the Mac's front does not see the laptop (it cannot dial it): %+v\n%.600s\n%s", ml, rr.Body, migMac.Fyrd.Log())
			}
			time.Sleep(50 * time.Millisecond)
		}
		if ml.Opened != "them" {
			t.Errorf("the Mac's link to the laptop was opened %q (the laptop dials: want them)", ml.Opened)
		}
	}},
}

func TestMigrationKeepsTheOwnerSignedIn(t *testing.T) {
	l := live(t)
	for i, s := range steps {
		s.apply(t, l)
		t.Run(s.name, func(t *testing.T) { checks(t, l, i) })
		if t.Failed() {
			return // the later steps start from a state that is already wrong
		}
	}
}

// checks runs after step n.
func checks(t *testing.T, l *authtest.Live, n int) {
	t.Helper()
	// 1. The fixture's two cookies still get the API on the laptop's loopback
	//    port (the laptop's browser) ...
	for name, c := range map[string]string{"local": l.Local, "tailnet": l.Tailnet} {
		r, err := l.Laptop.Get("/api/front/state", c)
		if err != nil || r.Status != 200 {
			t.Errorf("the %s cookie on loopback: %v %d", name, err, r.Status)
		}
	}
	// ... and through Serve (the phone): a session that is known is not
	// minted again, which is how the front shows it recognised the cookie.
	for name, c := range map[string]string{"local": l.Local, "tailnet": l.Tailnet} {
		r, err := authtest.Do(l.Phones.URL, authtest.Request{Path: "/api/front/state", Cookie: c})
		if err != nil || r.Status != 200 || r.Session() != "" {
			t.Errorf("the %s cookie through Serve: %v %d (minted %q; want 200, a known session)", name, err, r.Status, r.Session())
		}
	}
	// 2. Another browser on the phone, with no cookie: the phone's node came with
	//    the tailnet cookie, so it signs in silently and the session it gets works.
	r, err := authtest.Do(l.Phones.URL, authtest.Request{Path: "/api/front/state"})
	if err != nil || r.Status != 200 || r.Session() == "" {
		t.Fatalf("the phone through Serve with no cookie: %v %d session %q", err, r.Status, r.Session())
	}
	if r2, err := authtest.Do(l.Phones.URL, authtest.Request{Path: "/api/front/state", Cookie: r.Session()}); err != nil || r2.Status != 200 {
		t.Errorf("the new phone session: %v %d", err, r2.Status)
	}
	// 3. The front follows its hosts: its own, and the Mac once paired.
	want := []string{"laptop"}
	if n >= 1 {
		want = append(want, "mac")
	}
	if hosts, err := l.WaitHostsOnline(l.Local, 15*time.Second, want...); err != nil {
		t.Errorf("the front does not follow %v: %v %v", want, hosts, err)
	}
	// 4. `fyr open` over owner.sock mints a session.
	if session := fyrOpen(t, l); session == "" {
		t.Error("fyr open minted no session")
	} else if r, err := l.Laptop.Get("/api/front/state", session); err != nil || r.Status != 200 {
		t.Errorf("the session fyr open minted: %v %d", err, r.Status)
	}
	// 5. The desktop app signs in at its start, before its first page
	//    (V0.app-session-at-start), and that session works.
	app := desktop.Owner{Socket: l.Laptop.Sock(session.OwnerSocket)}
	origin := strings.Replace(l.Laptop.URL(), "127.0.0.1", "fyr.localhost", 1)
	if c, err := app.Session(origin, "", "Mozilla/5.0 (X11; Linux x86_64) FyrDesktop/linux"); err != nil || c == "" {
		t.Errorf("the desktop app got no session: %q %v", c, err)
	} else if r, err := l.Laptop.Get("/api/front/state", c); err != nil || r.Status != 200 {
		t.Errorf("the desktop app's session: %v %d", err, r.Status)
	}
	// 6. A browser with no session gets nothing.
	if r, err := l.Laptop.Get("/api/front/state", ""); err != nil || r.Status != 401 {
		t.Errorf("a browser with no session: %v %d (want 401)", err, r.Status)
	}
	// 7. Once paired, a paired host serves the laptop's old device through the
	//    front: the roster brought it there.
	if n >= 1 {
		end := time.Now().Add(30 * time.Second)
		for {
			r, err := l.Laptop.Get(l.Laptop.HostPath(l.Local, "mac", "/profiles"), l.Local)
			if err == nil && r.Status == 200 {
				break
			}
			if time.Now().After(end) {
				t.Errorf("the Mac's host through the front, as the laptop's old device: %v %d %.200s", err, r.Status, r.Body)
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// selfPort is the laptop's peer port, as its roster says.
func selfPort(t *testing.T, l *authtest.Live) int {
	t.Helper()
	r, err := l.Laptop.Roster()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range r.Members {
		if m.Self {
			return m.Port
		}
	}
	t.Fatal("the laptop has no peer port")
	return 0
}

// fyrOpen runs the real `fyr open` against the laptop's data folder, with a
// "browser" that writes the link it was given to a file, and redeems the
// link as that browser would.
func fyrOpen(t *testing.T, l *authtest.Live) string {
	t.Helper()
	bin, err := authtest.Binary("fyr")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "link")
	browser := filepath.Join(dir, "browser")
	if err := os.WriteFile(browser, []byte("#!/bin/sh\necho \"$1\" > '"+out+".tmp' && mv '"+out+".tmp' '"+out+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := authtest.Command(bin, "open", "-data", l.Laptop.Data)
	cmd.Env = append(cmd.Env, "FYR_BROWSER="+browser) // the one FYR_ variable a test sets on purpose, for fyr and not for fyrd
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fyr open: %v\n%s", err, b)
	}
	var link string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(out); err == nil {
			link = strings.TrimSpace(string(b))
			break
		}
	}
	if link == "" {
		t.Fatal("fyr open did not hand its browser a link")
	}
	session, err := authtest.Redeem(l.Laptop.URL(), link)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func hostsOf(l *authtest.Live) map[string]bool {
	h, _ := l.HostsOnline(l.Local)
	return h
}
