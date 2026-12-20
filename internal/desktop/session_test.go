package desktop

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeFyrd answers what the app's sign-in asks: the owner socket's one-time
// link, the front's /auth/status and /auth/once.
type fakeFyrd struct {
	owner  Owner
	origin string // the front's, as the link names it
	links  atomic.Int32
	agent  atomic.Value
	refuse atomic.Bool
	status string // what /auth/status answers instead, "" for the real one
}

func newFakeFyrd(t *testing.T) *fakeFyrd {
	t.Helper()
	f := &fakeFyrd{}
	front := http.NewServeMux()
	front.HandleFunc("GET /auth/status", func(w http.ResponseWriter, r *http.Request) {
		if f.status != "" {
			w.Write([]byte(f.status))
			return
		}
		state := "none"
		if c, err := r.Cookie("fyr_session"); err == nil && c.Value == "good" {
			state = "in"
		}
		json.NewEncoder(w).Encode(map[string]string{"state": state})
	})
	front.HandleFunc("POST /auth/once", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Token string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.Token != "tok" || r.Header.Get("X-Fyr") != "1" || f.refuse.Load() {
			w.WriteHeader(http.StatusGone)
			return
		}
		f.agent.Store(r.UserAgent())
		http.SetCookie(w, &http.Cookie{Name: "fyr_session", Value: "minted", Path: "/", HttpOnly: true})
		w.Write([]byte(`{"ok":true}`))
	})
	ts := httptest.NewServer(front)
	t.Cleanup(ts.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(ts.URL, "http://"))
	f.origin = "http://fyr.localhost:" + port
	f.owner = Owner{Socket: filepath.Join(t.TempDir(), "o.sock")}
	ln, err := net.Listen("unix", f.owner.Socket)
	if err != nil {
		t.Fatal(err)
	}
	sock := http.NewServeMux()
	sock.HandleFunc("POST /session/once", func(w http.ResponseWriter, r *http.Request) {
		f.links.Add(1)
		json.NewEncoder(w).Encode(map[string]string{"url": f.origin + "/auth/once#tok"})
	})
	hs := &http.Server{Handler: sock}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	return f
}

// V0.app-session-at-start: a cookie that works is kept and no link is asked
// for; none, or one fyrd does not know, gets a new session, made as the app.
func TestOwnerSessionMintsOnlyWhenThereIsNone(t *testing.T) {
	t.Parallel()
	f := newFakeFyrd(t)
	if c, err := f.owner.Session(f.origin, "good", "UA FyrDesktop/linux"); err != nil || c != "" || f.links.Load() != 0 {
		t.Fatalf("a session that works: cookie %q, err %v, %d links (want nothing new)", c, err, f.links.Load())
	}
	for i, have := range []string{"", "revoked"} {
		if c, err := f.owner.Session(f.origin, have, "UA FyrDesktop/linux"); err != nil || c != "minted" || f.links.Load() != int32(i+1) {
			t.Fatalf("have %q: cookie %q, err %v, %d links", have, c, err, f.links.Load())
		}
	}
	if a, _ := f.agent.Load().(string); a != "UA FyrDesktop/linux" {
		t.Fatalf("the device is named from user agent %q", a)
	}
}

// The app signs itself in only where it knows it is signed out: an answer it
// cannot read, another origin, a refused link or no fyrd make no session.
func TestOwnerSessionLeavesWhatItCannotTell(t *testing.T) {
	t.Parallel()
	f := newFakeFyrd(t)
	f.status = "<html>"
	if c, err := f.owner.Session(f.origin, "x", ""); err == nil || c != "" || f.links.Load() != 0 {
		t.Fatalf("an answer that is no status: %q %v, %d links", c, err, f.links.Load())
	}
	f.status = `{"state":"none"}`
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"state":"none"}`)) }))
	defer other.Close()
	if c, err := f.owner.Session(other.URL, "", ""); err == nil || c != "" {
		t.Fatalf("the link is for another origin: %q %v", c, err)
	}
	f.refuse.Store(true)
	if c, err := f.owner.Session(f.origin, "", ""); err == nil || c != "" {
		t.Fatalf("a refused link: %q %v", c, err)
	}
	if c, err := (Owner{Socket: "/nowhere"}).Session("http://127.0.0.1:1", "", ""); err == nil || c != "" {
		t.Fatalf("no fyrd: %q %v", c, err)
	}
}

// V0.app-session-at-start: the window gets its session before its first page,
// and that page is the one the owner asked for, not a sign-in page.
func TestChromeWindowHasASessionBeforeThePage(t *testing.T) {
	for _, c := range []struct {
		name, have, jar, mint string
		err                   error
	}{
		{name: "no cookie", jar: `[]`, mint: "minted"},
		{name: "a dead cookie", jar: `[{"name":"other","value":"y"},{"name":"fyr_session","value":"old"}]`, have: "old", mint: "minted"},
		{name: "a session that works", jar: `[{"name":"fyr_session","value":"good"}]`, have: "good"},
		{name: "fyrd does not answer", jar: `[]`, err: errors.New("down")},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, f, rec := newTestWindow(t)
			f.cookies = c.jar
			w.Session = func(have, ua string) (string, error) {
				rec.add("session " + have)
				if !strings.Contains(ua, "FyrDesktop/linux") {
					t.Errorf("user agent %q", ua)
				}
				return c.mint, c.err
			}
			open(t, w, f, "http://fyr.localhost:7777/?open=t_1")
			if c.mint != "" {
				m := f.waitFor("Network.setCookie", nil)
				if param(m, "name") != "fyr_session" || param(m, "value") != "minted" || param(m, "url") != "http://fyr.localhost:7777/" || param(m, "sameSite") != "Strict" ||
					!strings.Contains(string(m.Params), `"httpOnly":true`) || !strings.Contains(string(m.Params), `"expires":`) {
					t.Fatalf("cookie = %s", m.Params)
				}
			}
			if nav := f.waitFor("Page.navigate", nil); param(nav, "url") != "http://fyr.localhost:7777/?open=t_1" {
				t.Fatalf("navigate = %s", nav.Params)
			}
			rec.has(t, "session "+c.have)
			if c.mint == "" && f.saw("Network.setCookie") {
				t.Fatal("a cookie was set")
			}
		})
	}
}

// The first start's one-time link signs the window in by itself: no second
// session is asked for.
func TestChromeWindowOnALinkAsksForNoSession(t *testing.T) {
	w, f, _ := newTestWindow(t)
	w.Session = func(string, string) (string, error) { t.Error("asked for a session"); return "", nil }
	open(t, w, f, "http://fyr.localhost:7777/auth/once#tok")
	f.waitFor("Page.navigate", nil)
}
