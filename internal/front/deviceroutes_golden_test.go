package front

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/session"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// deviceFixture is a front with one client of each kind the device routes
// tell apart: phone (signed in, no passkey confirmation), desk (a session the
// owner socket made and confirmed: it passes the step-up), ro (read-only),
// gone (signed out, so it can be allowed again) and a browser that waits
// with a code.
type deviceFixture struct {
	f     *Front
	st    *session.Store
	tok   map[string]string // caller → session cookie
	names map[string]string // an id, client id or code → its placeholder
	id    map[string]string // a name → its device id
}

func newDeviceFixture(t *testing.T, withPeer bool) *deviceFixture {
	t.Helper()
	st, err := session.Open(kv{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	st.SetStepUp(session.DefaultStepUp) // as fyrd sets it
	opt := Options{Name: "desk", BuildID: "b", Auth: st, Store: &memKV{},
		RootSocket: filepath.Join(t.TempDir(), "no-helper.sock"),
		Web:        fstest.MapFS{"index.html": {Data: []byte("<title>Fyr</title>")}}}
	if withPeer {
		opt.Peer = &peer.Env{}
	}
	fx := &deviceFixture{f: New(opt, nil), st: st, tok: map[string]string{}, names: map[string]string{}, id: map[string]string{}}
	mint := func(name, how string) *session.Device {
		tok, d := st.Mint(how, name)
		fx.tok[name] = tok
		fx.id[name] = d.ID
		fx.names[d.ID] = "<" + name + ">"
		fx.names[d.Client()] = "<" + name + "-client>"
		return d
	}
	mint("phone", session.HowLink)
	mint("desk", session.HowLocal)
	if _, err := st.ConfirmLocal(fx.tok["desk"]); err != nil {
		t.Fatal(err)
	}
	ro := mint("ro", session.HowLink)
	if _, err := st.SetReadOnly(ro.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	gone := mint("gone", session.HowLink)
	st.Revoke(gone.ID, "test")
	_, wait, err := st.Pending(session.HowCode, "waiting", "")
	if err != nil {
		t.Fatal(err)
	}
	fx.id["waiting"] = wait.ID
	fx.names[wait.ID] = "<waiting>"
	fx.names[wait.Client()] = "<waiting-client>"
	fx.names[wait.Code] = "<code>"
	fx.id["code"] = wait.Code
	return fx
}

// expand puts the fixture's ids into a body: {phone} is phone's device id,
// {code} the waiting browser's code.
func (fx *deviceFixture) expand(s string) string {
	for k, v := range fx.id {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

var (
	goldenTime  = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
	goldenToken = regexp.MustCompile(`/auth/once#[^"]+`)
	goldenBlob  = regexp.MustCompile(`"(qr|svg|challenge)":"(?:[^"\\]|\\.)*"`)
	goldenB64ID = regexp.MustCompile(`"id":"[A-Za-z0-9_-]{22}"`)
	goldenCode  = regexp.MustCompile(`"code":"[A-Z0-9]{8}"`)
)

// normal is a reply with what changes from run to run (ids, codes, times,
// tokens, QR codes, challenges) put as placeholders.
func (fx *deviceFixture) normal(b string) string {
	keys := make([]string, 0, len(fx.names))
	for k := range fx.names {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		b = strings.ReplaceAll(b, k, fx.names[k])
	}
	b = goldenTime.ReplaceAllString(b, "<time>")
	b = goldenToken.ReplaceAllString(b, "/auth/once#<token>")
	b = goldenBlob.ReplaceAllString(b, `"$1":"<blob>"`)
	b = goldenB64ID.ReplaceAllString(b, `"id":"<b64id>"`)
	b = goldenCode.ReplaceAllString(b, `"code":"<new code>"`)
	return strings.TrimRight(b, "\n")
}

type routeCase struct{ method, path, body string }

func (c routeCase) String() string {
	if c.body == "" {
		return c.method + " " + c.path
	}
	return c.method + " " + c.path + " " + c.body
}

func readReply(resp *http.Response) (int, string) {
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// TestDeviceRoutesGolden pins every device and sign-in route's reply (status
// and bytes) and its guard: who may call it, and which calls need the passkey
// step-up. The owner socket is called as the machine; the browser's routes
// with no session, as phone (signed in, not confirmed), desk (confirmed) and
// ro (read-only, through the front's lock gate). Each call gets a fresh
// fixture. go test -run TestDeviceRoutesGolden -update rewrites the file.
func TestDeviceRoutesGolden(t *testing.T) {
	var out strings.Builder
	owner := []routeCase{
		{"POST", "/session/once", ""},
		{"POST", "/session/confirm", `{"cookie":"{desk-cookie}"}`},
		{"POST", "/session/confirm", `{"cookie":"{phone-cookie}"}`},
		{"POST", "/session/confirm", `{"cookie":"{ro-cookie}"}`},
		{"POST", "/session/confirm", `not json`},
		{"POST", "/device/add", `{"name":"tablet"}`},
		{"POST", "/device/add", ``},
		{"POST", "/device/add", `not json`},
		{"POST", "/device/approve", `{"code":"{code}"}`},
		{"POST", "/device/approve", `{"code":"WRONG123"}`},
		{"POST", "/device/approve", `{"id":"{waiting}"}`},
		{"POST", "/device/approve", ``},
		{"POST", "/device/revoke", `{"id":"{phone}"}`},
		{"POST", "/device/revoke", `{"id":"nobody"}`},
		{"POST", "/device/revoke", ``},
		{"POST", "/device/allow", `{"id":"{gone}"}`},
		{"POST", "/device/allow", `{"id":"nobody"}`},
		{"POST", "/device/allow", ``},
		{"POST", "/device/readonly", `{"id":"{phone}","on":true}`},
		{"POST", "/device/readonly", `{"id":"{ro}","on":false}`},
		{"POST", "/device/readonly", `{"id":"{phone}"}`},
		{"POST", "/device/readonly", `{"id":"nobody","on":true}`},
		{"POST", "/device/readonly", ``},
		{"POST", "/device/unlock-setup", `{"id":"{ro}"}`},
		{"POST", "/device/unlock-setup", `{"id":"nobody"}`},
		{"POST", "/device/unlock-setup", ``},
		{"POST", "/device/unlock-remove", `{"id":"{ro}"}`},
		{"POST", "/device/unlock-remove", `{"id":"nobody"}`},
		{"POST", "/device/unlock-remove", ``},
		{"GET", "/root/keys", ""},
		{"GET", "/device/list", ""},
		{"GET", "/auth/status", ""},
		{"POST", "/auth/mode", `{"mode":"observe"}`},
		{"GET", "/device/nothing", ""},
	}
	out.WriteString("# The owner socket (the machine's own command)\n\n")
	for _, c := range owner {
		fx := newDeviceFixture(t, false)
		body := strings.NewReplacer("{desk-cookie}", fx.tok["desk"], "{phone-cookie}", fx.tok["phone"], "{ro-cookie}", fx.tok["ro"]).Replace(c.body)
		r := httptest.NewRequest(c.method, "http://owner"+c.path, strings.NewReader(fx.expand(body)))
		code, b := readReply(serveOne(fx.f.OwnerHandler("http://fyr.localhost:7777"), r))
		fmt.Fprintf(&out, "== %s\n%d %s\n\n", c, code, fx.normal(b))
	}
	// A front that keeps no sessions answers every owner route the same.
	out.WriteString("# The owner socket on a front that keeps no sessions\n\n")
	noAuth := New(Options{Name: "desk", BuildID: "b"}, nil)
	for _, c := range owner {
		if strings.Contains(c.body, "cookie") || c.path == "/device/nothing" {
			continue
		}
		r := httptest.NewRequest(c.method, "http://owner"+c.path, strings.NewReader(c.body))
		code, b := readReply(serveOne(noAuth.OwnerHandler("http://fyr.localhost:7777"), r))
		fmt.Fprintf(&out, "== %s\n%d %s\n\n", c, code, strings.TrimRight(b, "\n"))
	}

	browser := []routeCase{
		{"GET", "/api/front/auth/state", ""},
		{"POST", "/api/front/auth/approve", `{"code":"{code}"}`},
		{"POST", "/api/front/auth/approve", `{"id":"{waiting}"}`},
		{"POST", "/api/front/auth/approve", `{"code":"WRONG123"}`},
		{"POST", "/api/front/auth/approve", ``},
		{"POST", "/api/front/auth/deny", `{"id":"{waiting}"}`},
		{"POST", "/api/front/auth/deny", `{"id":"nobody"}`},
		{"POST", "/api/front/auth/deny", ``},
		{"POST", "/api/front/auth/revoke", `{"id":"{phone}"}`},
		{"POST", "/api/front/auth/revoke", `{"id":"{ro}"}`},
		{"POST", "/api/front/auth/revoke", `{"id":"nobody"}`},
		{"POST", "/api/front/auth/revoke", ``},
		{"POST", "/api/front/auth/allow", `{"id":"{gone}"}`},
		{"POST", "/api/front/auth/allow", `{"id":"nobody"}`},
		{"POST", "/api/front/auth/allow", ``},
		{"POST", "/api/front/auth/add", `{"name":"tablet"}`},
		{"POST", "/api/front/auth/add", ``},
		{"POST", "/api/front/auth/add", `not json`},
		{"POST", "/api/front/auth/readonly", `{"id":"{phone}","on":true}`},
		{"POST", "/api/front/auth/readonly", `{"id":"{ro}","on":false}`},
		{"POST", "/api/front/auth/readonly", `{"id":"{phone}"}`},
		{"POST", "/api/front/auth/readonly", `{"id":"nobody","on":true}`},
		{"POST", "/api/front/auth/readonly", ``},
		{"POST", "/api/front/auth/unlock-setup", `{"id":"{ro}"}`},
		{"POST", "/api/front/auth/unlock-setup", `{"id":"nobody"}`},
		{"POST", "/api/front/auth/unlock-setup", ``},
		{"POST", "/api/front/auth/unlock-remove", `{"id":"{ro}"}`},
		{"POST", "/api/front/auth/unlock-remove", `{"id":"nobody"}`},
		{"POST", "/api/front/auth/unlock-remove", ``},
		{"POST", "/api/front/auth/mode", `{"mode":"observe"}`},
		{"POST", "/api/front/auth/passkey/challenge", `{"purpose":"enrol"}`},
		{"POST", "/api/front/auth/passkey/challenge", `{"purpose":"unlock"}`},
		{"POST", "/api/front/auth/passkey/challenge", `{"purpose":"confirm"}`},
		{"POST", "/api/front/auth/passkey/challenge", `{"purpose":"other"}`},
		{"POST", "/api/front/auth/passkey/challenge", ``},
		{"POST", "/api/front/auth/passkey/enrol", `{}`},
		{"POST", "/api/front/auth/passkey/enrol", ``},
		{"POST", "/api/front/auth/unlock", `{}`},
		{"POST", "/api/front/auth/confirm", `{}`},
		{"POST", "/api/front/auth/lock", ``},
		{"POST", "/api/front/root/key/challenge", ``},
		{"POST", "/api/front/root/key", `{}`},
		{"POST", "/api/front/root/key/forget", `{"id":"nobody"}`},
		{"POST", "/api/front/root/key/forget", ``},
		{"POST", "/auth/once", `{"token":"nothing"}`},
		{"POST", "/auth/once", ``},
		{"POST", "/auth/code", ``},
		{"GET", "/auth/status", ""},
	}
	// The peer routes, as far as their guard and body checks go (the fixture's
	// peer side has no roster to act on).
	peerCases := []routeCase{
		{"GET", "/api/front/peer/state", ""},
		{"POST", "/api/front/peer/invite", `{}`},
		{"POST", "/api/front/peer/remove", ``},
		{"POST", "/api/front/peer/ignore", ``},
		{"POST", "/api/front/peer/join", ``},
	}
	callers := []string{"none", "phone", "desk", "ro"}
	out.WriteString("# The browser\n\n")
	run := func(c routeCase, caller string, withPeer, bare bool) {
		fx := newDeviceFixture(t, withPeer)
		h := fx.f.Handler()
		if bare { // the routes alone: their own guard, without the front's middleware
			mux := access.NewMux()
			fx.f.authAPI(mux)
			fx.f.peerAPI(mux)
			h = mux
		}
		r := httptest.NewRequest(c.method, "http://fyr.localhost:7777"+c.path, strings.NewReader(fx.expand(c.body)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Fyr", "1")
		r.Header.Set("Origin", "http://fyr.localhost:7777")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Chrome/140.0")
		if caller != "none" {
			r.AddCookie(&http.Cookie{Name: session.Cookie, Value: fx.tok[caller]})
		}
		var resp *http.Response
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%s [%s]: %v", c, caller, p)
				}
			}()
			resp = serveOne(h, r)
		}()
		if resp == nil {
			return
		}
		code, b := readReply(resp)
		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			b = "<html page>"
		}
		set := ""
		if sessionCookie(resp) != nil {
			set = " (sets a session)"
		}
		fmt.Fprintf(&out, "== %s [%s]%s\n%d %s\n\n", c, caller, set, code, fx.normal(b))
	}
	for _, c := range browser {
		for _, caller := range callers {
			run(c, caller, false, false)
		}
	}
	out.WriteString("# The browser's peer routes\n\n")
	for _, c := range peerCases {
		for _, caller := range callers {
			if (c.path == "/api/front/peer/state" && caller != "none") || (c.path == "/api/front/peer/invite" && caller == "desk") {
				continue // they act on the roster, which the fixture has not
			}
			run(c, caller, true, false)
		}
	}
	// The front's middleware answers a call with no session before a route
	// does; each route still refuses one by itself.
	out.WriteString("# The browser's routes without the front's middleware, with no session\n\n")
	for _, c := range append(browser, peerCases...) {
		if strings.HasPrefix(c.path, "/api/front/") {
			run(c, "none", true, true)
		}
	}

	golden := filepath.Join("testdata", "device_routes.golden")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (go test -run TestDeviceRoutesGolden -update writes it)", err)
	}
	if got := out.String(); got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("the device routes changed at line %d:\n got %s\nwant %s", i+1, g, w)
			}
		}
	}
}
