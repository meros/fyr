package desktop

import (
	"bufio"
	"encoding/json"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cdp"
)

// fakeChromium answers every command with {} (Browser.getVersion with a user
// agent) and lets the test send events, as Chromium does on its pipe.
type fakeChromium struct {
	t    *testing.T
	args []string

	mu   sync.Mutex
	cmds []cdp.Msg
	out  io.WriteCloser // to the app
	got  chan cdp.Msg

	cookies string // the jar Network.getCookies answers, a JSON list
}

// saw: the app sent method.
func (f *fakeChromium) saw(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.cmds {
		if m.Method == method {
			return true
		}
	}
	return false
}

func (f *fakeChromium) start(args []string) (*exec.Cmd, io.ReadCloser, io.WriteCloser, error) {
	f.args = args
	appR, chromeW := io.Pipe() // Chromium -> app
	chromeR, appW := io.Pipe() // app -> Chromium
	f.out = chromeW
	f.got = make(chan cdp.Msg, 256)
	go func() {
		br := bufio.NewReader(chromeR)
		for {
			b, err := br.ReadBytes(0)
			if err != nil {
				return
			}
			var m cdp.Msg
			json.Unmarshal(b[:len(b)-1], &m)
			f.mu.Lock()
			f.cmds = append(f.cmds, m)
			f.mu.Unlock()
			res := `{}`
			switch m.Method {
			case "Browser.getVersion":
				res = `{"userAgent":"Mozilla/5.0 Chrome/157.0.0.0"}`
			case "Network.getCookies":
				if f.cookies != "" {
					res = `{"cookies":` + f.cookies + `}`
				}
			case "Browser.getWindowForTarget":
				res = `{"windowId":1,"bounds":{"left":10,"top":20,"width":1100,"height":750,"windowState":"normal"}}`
			}
			f.write(`{"id":` + itoa(m.ID) + `,"result":` + res + `}`)
			f.got <- m
		}
	}()
	return nil, appR, appW, nil
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func (f *fakeChromium) write(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out.Write(append([]byte(s), 0))
}

func (f *fakeChromium) event(session, method, params string) {
	s := ""
	if session != "" {
		s = `,"sessionId":"` + session + `"`
	}
	f.write(`{"method":"` + method + `","params":` + params + s + `}`)
}

// waitFor waits for a command that matches, after the ones seen before.
func (f *fakeChromium) waitFor(method string, match func(cdp.Msg) bool) cdp.Msg {
	f.t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case m := <-f.got:
			if m.Method == method && (match == nil || match(m)) {
				return m
			}
		case <-deadline:
			f.t.Fatalf("no %s", method)
		}
	}
}

func param(m cdp.Msg, k string) string {
	var p map[string]any
	json.Unmarshal(m.Params, &p)
	s, _ := p[k].(string)
	return s
}

func newTestWindow(t *testing.T) (*Chrome, *fakeChromium, *testRecord) {
	f := &fakeChromium{t: t}
	rec := &testRecord{signedOut: true}
	w := &Chrome{
		Profile: "/p", Size: Geometry{Width: 1000, Height: 700},
		Origin:     func() string { return "http://fyr.localhost:7777" },
		SignedOut:  func() bool { rec.add("signedOut"); return rec.signedOut },
		LoadFailed: func() { rec.add("loadFailed") },
		External:   func(u string) { rec.add("external " + u) },
		Bridge: func(m []byte) (any, error) {
			rec.add("bridge " + string(m))
			return map[string]bool{"on": true}, nil
		},
		Start: f.start,
	}
	return w, f, rec
}

type testRecord struct {
	mu        sync.Mutex
	got       []string
	signedOut bool
}

func (r *testRecord) add(s string) { r.mu.Lock(); r.got = append(r.got, s); r.mu.Unlock() }
func (r *testRecord) has(t *testing.T, s string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		r.mu.Lock()
		for _, g := range r.got {
			if g == s {
				r.mu.Unlock()
				return
			}
		}
		r.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", s, r.got)
}

// open starts the window and attaches its page as Chromium does.
func open(t *testing.T, w *Chrome, f *fakeChromium, u string) {
	t.Helper()
	w.Show(u)
	f.waitFor("Target.setAutoAttach", nil)
	f.event("", "Target.attachedToTarget", `{"sessionId":"S","targetInfo":{"targetId":"T","type":"page","url":"about:blank"},"waitingForDebugger":false}`)
}

// the app window starts on Fyr's origin (a stable app id),
// gets the bridge, the user agent and the request hooks, and only then loads
// the page the app wants.
func TestChromeWindowHooksComeBeforeThePage(t *testing.T) {
	w, f, _ := newTestWindow(t)
	left, top := 120, 80
	w.Size.Left, w.Size.Top = &left, &top
	open(t, w, f, "http://fyr.localhost:7777/?open=t_1")
	if got := f.args[len(f.args)-1]; got != "--app=http://fyr.localhost:7777/" {
		t.Fatalf("boot flag = %q", got)
	}
	joined := strings.Join(f.args, " ")
	if !strings.Contains(joined, "--remote-debugging-pipe") || !strings.Contains(joined, "--window-size=1000,700") || !strings.Contains(joined, "--window-position=120,80") || !strings.Contains(joined, "--class="+AppID) {
		t.Fatalf("args = %q", f.args)
	}
	ua := f.waitFor("Emulation.setUserAgentOverride", nil)
	if param(ua, "userAgent") != "Mozilla/5.0 Chrome/157.0.0.0 FyrDesktop/linux" {
		t.Fatalf("user agent = %s", ua.Params)
	}
	if sw := f.waitFor("Storage.clearDataForOrigin", nil); param(sw, "storageTypes") != "service_workers" || param(sw, "origin") != "http://fyr.localhost:7777" {
		t.Fatalf("clear = %s", sw.Params)
	}
	f.waitFor("Runtime.addBinding", nil)
	sc := f.waitFor("Page.addScriptToEvaluateOnNewDocument", nil)
	if !strings.Contains(param(sc, "source"), "messageHandlers: { fyrPush }") {
		t.Fatalf("bridge script = %s", sc.Params)
	}
	f.waitFor("Fetch.enable", nil)
	nav := f.waitFor("Page.navigate", nil)
	if param(nav, "url") != "http://fyr.localhost:7777/?open=t_1" || nav.SessionID != "S" {
		t.Fatalf("navigate = %s on %q", nav.Params, nav.SessionID)
	}
}

// A main-frame 401 asks for a new link instead of showing the signed-out page;
// a frame's own 401 is the frame's.
func TestChromeWindowSignsInOnA401(t *testing.T) {
	w, f, rec := newTestWindow(t)
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	f.event("S", "Fetch.requestPaused", `{"requestId":"r1","request":{"url":"http://fyr.localhost:7777/"},"frameId":"T","resourceType":"Document","responseStatusCode":401}`)
	if m := f.waitFor("Fetch.failRequest", nil); param(m, "requestId") != "r1" {
		t.Fatalf("failed %s", m.Params)
	}
	rec.has(t, "signedOut")
	f.event("S", "Fetch.requestPaused", `{"requestId":"r2","request":{"url":"http://fyr.localhost:7777/api/previews/p/"},"frameId":"F2","resourceType":"Document","responseStatusCode":401}`)
	if m := f.waitFor("Fetch.continueRequest", nil); param(m, "requestId") != "r2" {
		t.Fatalf("continued %s", m.Params)
	}
}

// A main-frame navigation off Fyr goes to the default browser; a failed load
// tells the app.
func TestChromeWindowSendsLinksOutAndReportsFailures(t *testing.T) {
	w, f, rec := newTestWindow(t)
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	f.event("S", "Fetch.requestPaused", `{"requestId":"r1","request":{"url":"https://github.com/acme/x/pull/1"},"frameId":"T","resourceType":"Document"}`)
	f.waitFor("Fetch.failRequest", func(m cdp.Msg) bool { return param(m, "requestId") == "r1" })
	rec.has(t, "external https://github.com/acme/x/pull/1")
	f.event("S", "Fetch.requestPaused", `{"requestId":"r2","request":{"url":"http://fyr.localhost:7777/"},"frameId":"T","resourceType":"Document","responseErrorReason":"ConnectionRefused"}`)
	f.waitFor("Fetch.continueRequest", func(m cdp.Msg) bool { return param(m, "requestId") == "r2" })
	rec.has(t, "loadFailed")
	// A window a page opens off Fyr closes and the link goes out.
	f.event("", "Target.attachedToTarget", `{"sessionId":"P","targetInfo":{"targetId":"T2","type":"page","url":"https://example.com/","openerId":"T"},"waitingForDebugger":true}`)
	f.waitFor("Target.closeTarget", func(m cdp.Msg) bool { return param(m, "targetId") == "T2" })
	rec.has(t, "external https://example.com/")
}

// The bridge answers only the window's main frame on Fyr's origin.
func TestChromeWindowBridgeAnswersOnlyFyr(t *testing.T) {
	w, f, rec := newTestWindow(t)
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	f.event("S", "Runtime.executionContextCreated", `{"context":{"id":1,"origin":"http://fyr.localhost:7777","auxData":{"frameId":"T","isDefault":true}}}`)
	f.event("S", "Runtime.executionContextCreated", `{"context":{"id":2,"origin":"http://fyr.localhost:7777","auxData":{"frameId":"F2","isDefault":true}}}`)
	f.event("S", "Runtime.bindingCalled", `{"name":"fyrBridge","payload":"{\"id\":7,\"m\":{\"op\":\"from-frame\"}}","executionContextId":2}`)
	f.event("S", "Runtime.bindingCalled", `{"name":"fyrBridge","payload":"{\"id\":8,\"m\":{\"op\":\"status\"}}","executionContextId":1}`)
	ev := f.waitFor("Runtime.evaluate", nil)
	if e := param(ev, "expression"); e != `window.__fyrBridgeReply(8,true,{"on":true})` {
		t.Fatalf("reply = %s", e)
	}
	rec.has(t, `bridge {"op":"status"}`)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, g := range rec.got {
		if strings.Contains(g, "from-frame") {
			t.Fatal("a frame's call reached the bridge")
		}
	}
}

// Before Fyr's origin is known the window waits for the first link, then
// opens on its origin and loads it.
func TestChromeWindowWaitsForTheFirstLink(t *testing.T) {
	f := &fakeChromium{t: t}
	origin := ""
	var mu sync.Mutex
	w := &Chrome{Profile: "/p", Start: f.start, Origin: func() string { mu.Lock(); defer mu.Unlock(); return origin }}
	w.Show("")
	if w.Running() {
		t.Fatal("started without an origin")
	}
	mu.Lock()
	origin = "http://fyr.localhost:7777"
	mu.Unlock()
	w.Load("http://fyr.localhost:7777/auth/once?t=x")
	f.waitFor("Target.setAutoAttach", nil)
	f.event("", "Target.attachedToTarget", `{"sessionId":"S","targetInfo":{"targetId":"T","type":"page","url":"about:blank"}}`)
	if nav := f.waitFor("Page.navigate", nil); param(nav, "url") != "http://fyr.localhost:7777/auth/once?t=x" {
		t.Fatalf("navigate = %s", nav.Params)
	}
}

// The user agent is a flag built from the binary's version, so it holds from
// the first request.
func TestChromeUserAgentFromVersion(t *testing.T) {
	if got := UserAgent("Chromium 157.0.8103.50 \n"); got != "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36 FyrDesktop/linux" {
		t.Fatalf("UserAgent = %q", got)
	}
	if got := UserAgent("Google Chrome 158.0.8127.36"); !strings.Contains(got, "Chrome/158.0.0.0") {
		t.Fatalf("UserAgent = %q", got)
	}
	if UserAgent("nonsense") != "" {
		t.Fatal("a version without a number makes a user agent")
	}
	a := strings.Join(ChromeArgs("/p", "UA x", Geometry{}, "http://o/"), " ")
	if !strings.Contains(a, "--user-agent=UA x") {
		t.Fatalf("args = %s", a)
	}
}

// A page whose process dies loads again where it was.
func TestChromeWindowReloadsACrashedPage(t *testing.T) {
	w, f, _ := newTestWindow(t)
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	f.event("S", "Page.frameNavigated", `{"frame":{"id":"T","url":"http://fyr.localhost:7777/?open=t_9"}}`)
	f.event("S", "Inspector.targetCrashed", `{}`)
	if nav := f.waitFor("Page.navigate", nil); param(nav, "url") != "http://fyr.localhost:7777/?open=t_9" {
		t.Fatalf("navigate = %s", nav.Params)
	}
}

// Chromium opens a bare app window only for an
// --app page on a web-safe scheme; about:blank gave a tabbed browser window.
// Every boot page is http(s).
func TestChromeBootPageIsWebSafe(t *testing.T) {
	for _, c := range []struct {
		origin, want, boot string
	}{
		{"http://fyr.localhost:7777", "", "http://fyr.localhost:7777/"},
		{"http://fyr.localhost:7777", "http://fyr.localhost:7777/?open=t_1", "http://fyr.localhost:7777/"},
		{"", "https://host-a.example.com/auth/once?t=x", "https://host-a.example.com/"},
		{"", "data:text/html,offline", "http://fyr.localhost/"},
		{"", "", ""},
	} {
		o := c.origin
		w := &Chrome{Origin: func() string { return o }, want: c.want}
		got := w.bootURL()
		if got != c.boot {
			t.Errorf("origin %q want %q: boot = %q, want %q", c.origin, c.want, got, c.boot)
		}
		if got != "" && !strings.HasPrefix(got, "http://") && !strings.HasPrefix(got, "https://") {
			t.Errorf("boot %q is not a scheme Chromium honours for --app", got)
		}
	}
}

// chromiumAppID is the Wayland app id Chromium gives an --app window: the
// page's host and path, with "/" as "_", between "chrome-" and the profile's
// folder. Read from real windows (docs/changes/desktop-app-id.md).
func chromiumAppID(t *testing.T, page string) string {
	t.Helper()
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	return "chrome-" + u.Hostname() + "_" + strings.ReplaceAll(u.Path, "/", "_") + "-Default"
}

// V0.desktop-app-id: whatever the window starts on, its app id and its X11
// class are the name of the one .desktop file, so every shell finds Fyr's name
// and icon.
func TestDesktopEntryIsNamedAfterTheWindow(t *testing.T) {
	for _, c := range []struct{ origin, want string }{
		{"http://fyr.localhost:7777", ""},
		{"http://fyr.localhost:7777", "http://fyr.localhost:7777/?open=t_1"},
		{"", "http://fyr.localhost:7790/auth/once?t=x"}, // the first link
		{"", "data:text/html,offline"},                  // nothing answers yet
	} {
		w := &Chrome{Origin: func() string { return c.origin }, want: c.want}
		boot := w.bootURL()
		if got := chromiumAppID(t, boot); got != AppID {
			t.Errorf("origin %q want %q: the window on %q gets the app id %q, not %q", c.origin, c.want, boot, got, AppID)
		}
		if args := ChromeArgs("/p", "", Geometry{}, boot); !slices.Contains(args, "--class="+AppID) {
			t.Errorf("args = %q: the X11 class is not %q", args, AppID)
		}
	}

	files, err := filepath.Glob("../../cmd/fyr-desktop/*.desktop")
	if err != nil || len(files) != 1 {
		t.Fatalf("desktop entries = %q (%v), want one", files, err)
	}
	if got := strings.TrimSuffix(filepath.Base(files[0]), ".desktop"); got != AppID {
		t.Errorf("the entry is named %q, the window's app id is %q", got, AppID)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	for _, l := range []string{"Name=Fyr", "Icon=io.github.meros.Fyr", "StartupWMClass=" + AppID} {
		if !slices.Contains(lines, l) {
			t.Errorf("the entry has no line %q:\n%s", l, b)
		}
	}
}

// Disallowed URI schemes (file://, ssh://, smb://) are blocked in both main
// frame and popups and are never forwarded to the desktop external launcher.
func TestChromeWindowBlocksDisallowedExternalSchemes(t *testing.T) {
	w, f, rec := newTestWindow(t)
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)

	for i, bad := range []string{"file:///etc/passwd", "ssh://host-a.example.com", "smb://host-a.example.com/share"} {
		rid := "bad" + itoa(int64(i))
		f.event("S", "Fetch.requestPaused", `{"requestId":"`+rid+`","request":{"url":"`+bad+`"},"frameId":"T","resourceType":"Document"}`)
		f.waitFor("Fetch.failRequest", func(m cdp.Msg) bool { return param(m, "requestId") == rid })
	}
	f.event("", "Target.attachedToTarget", `{"sessionId":"Pbad","targetInfo":{"targetId":"Tbad","type":"page","url":"file:///etc/passwd","openerId":"T"},"waitingForDebugger":true}`)
	f.waitFor("Target.closeTarget", func(m cdp.Msg) bool { return param(m, "targetId") == "Tbad" })

	// Allowed mailto still goes through External.
	f.event("S", "Fetch.requestPaused", `{"requestId":"ok1","request":{"url":"mailto:a@example.com"},"frameId":"T","resourceType":"Document"}`)
	f.waitFor("Fetch.failRequest", func(m cdp.Msg) bool { return param(m, "requestId") == "ok1" })
	rec.has(t, "external mailto:a@example.com")

	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, g := range rec.got {
		if strings.Contains(g, "file://") || strings.Contains(g, "ssh://") || strings.Contains(g, "smb://") {
			t.Fatalf("disallowed scheme reached External: %q", g)
		}
	}
}

// An unmarshalable bridge reply rejects the page's Promise cleanly instead of
// injecting broken JS syntax (`__fyrBridgeReply(id,true,)`).
func TestChromeBridgeMarshalErrorRejectsCleanly(t *testing.T) {
	w, f, _ := newTestWindow(t)
	w.Bridge = func([]byte) (any, error) { return math.NaN(), nil }
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	f.event("S", "Runtime.executionContextCreated", `{"context":{"id":1,"origin":"http://fyr.localhost:7777","auxData":{"frameId":"T","isDefault":true}}}`)
	f.event("S", "Runtime.bindingCalled", `{"name":"fyrBridge","payload":"{\"id\":9,\"m\":{\"op\":\"status\"}}","executionContextId":1}`)
	ev := f.waitFor("Runtime.evaluate", nil)
	expr := param(ev, "expression")
	if !strings.HasPrefix(expr, `window.__fyrBridgeReply(9,false,"`) || !strings.HasSuffix(expr, `")`) {
		t.Fatalf("unexpected reply expression: %s", expr)
	}
}

// Concurrent snapshotBounds, Show, Load, and Quit are race-free.
func TestChromeConcurrentBoundsAndQuitRaceFree(t *testing.T) {
	w, f, _ := newTestWindow(t)
	var boundsMu sync.Mutex
	var last Geometry
	w.Bounds = func(g Geometry) {
		boundsMu.Lock()
		last = g
		boundsMu.Unlock()
	}
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)

	w.mu.Lock()
	r := w.run
	w.mu.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				w.snapshotBounds(r)
				w.Show("http://fyr.localhost:7777/?open=t_1")
				w.Load("http://fyr.localhost:7777/?open=t_2")
			}
		}()
	}
	wg.Wait()

	// Close the fake browser pipe when Browser.close arrives so Quit returns promptly.
	go func() {
		f.waitFor("Browser.close", nil)
		f.mu.Lock()
		f.out.Close()
		f.mu.Unlock()
	}()
	w.Quit()

	boundsMu.Lock()
	got := last
	boundsMu.Unlock()
	if got.Width != 1100 || got.Height != 750 {
		t.Fatalf("expected updated bounds 1100x750, got %+v", got)
	}
}

// the page's {op: "confirm"} goes to the Confirm hook with
// the window's own session, read from the browser's jar, and never to the push
// bridge; a frame gets nothing.
func TestChromeWindowConfirmSendsTheWindowsSession(t *testing.T) {
	w, f, rec := newTestWindow(t)
	f.cookies = `[{"name":"other","value":"x"},{"name":"` + sessionCookie + `","value":"sess-1"}]`
	w.Confirm = func(c string) (any, error) {
		rec.add("confirm " + c)
		return map[string]bool{"ok": true}, nil
	}
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	f.event("S", "Runtime.executionContextCreated", `{"context":{"id":1,"origin":"http://fyr.localhost:7777","auxData":{"frameId":"T","isDefault":true}}}`)
	f.event("S", "Runtime.executionContextCreated", `{"context":{"id":2,"origin":"http://fyr.localhost:7777","auxData":{"frameId":"F2","isDefault":true}}}`)
	f.event("S", "Runtime.bindingCalled", `{"name":"fyrBridge","payload":"{\"id\":6,\"m\":{\"op\":\"confirm\"}}","executionContextId":2}`)
	f.event("S", "Runtime.bindingCalled", `{"name":"fyrBridge","payload":"{\"id\":9,\"m\":{\"op\":\"confirm\"}}","executionContextId":1}`)
	ev := f.waitFor("Runtime.evaluate", func(m cdp.Msg) bool { return strings.Contains(param(m, "expression"), "__fyrBridgeReply") })
	if e := param(ev, "expression"); e != `window.__fyrBridgeReply(9,true,{"ok":true})` {
		t.Fatalf("reply = %s", e)
	}
	rec.has(t, "confirm sess-1")
	rec.mu.Lock()
	defer rec.mu.Unlock()
	n := 0
	for _, g := range rec.got {
		if strings.HasPrefix(g, "confirm") {
			n++
		}
		if strings.HasPrefix(g, "bridge") {
			t.Fatalf("confirm reached the push bridge: %q", g)
		}
	}
	if n != 1 {
		t.Fatalf("a frame's confirm reached the hook: %q", rec.got)
	}
}

// V0.linux-quick-entry: the app acts as the client its window is signed in as,
// so it learns the window's session when a page of Fyr loads, and again only
// when it is another one. A frame's load says nothing about it.
func TestChromeWindowTellsTheAppItsSession(t *testing.T) {
	w, f, rec := newTestWindow(t)
	f.cookies = `[{"name":"` + sessionCookie + `","value":"sess-1"}]`
	w.SignedIn = func(c string) { rec.add("session " + c) }
	open(t, w, f, "")
	f.waitFor("Page.navigate", nil)
	nav := func(frame, parent, u string) {
		f.event("S", "Page.frameNavigated", `{"frame":{"id":"`+frame+`","parentId":"`+parent+`","url":"`+u+`"}}`)
	}
	nav("F2", "T", "http://fyr.localhost:7777/api/previews/x")
	nav("T", "", "http://fyr.localhost:7777/")
	rec.has(t, "session sess-1")
	nav("T", "", "http://fyr.localhost:7777/?open=t_1")
	f.waitFor("Network.getCookies", nil)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.got) != 1 {
		t.Fatalf("told more than once: %q", rec.got)
	}
}
