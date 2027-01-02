package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestExternalLinksLeaveForTheBrowser(t *testing.T) {
	o := "http://fyr.localhost:7777"
	for link, want := range map[string]bool{
		"http://fyr.localhost:7777/?open=a":        false,
		"http://FYR.localhost:7777/api/previews/x": false,
		"about:blank":                         false,
		"blob:http://fyr.localhost:7777/123":  false,
		"https://github.com/meros/fyr/pull/1": true,
		"HTTPS://example.com/path":            true,
		"http://fyr.localhost:8888/":          true, // another install's port is another app
		"mailto:a@example.com":                true,
		"MAILTO:a@example.com":                true,
		"file:///etc/passwd":                  false,
		"FILE:///etc/passwd":                  false,
		"ssh://host-a.example.com":            false,
		"smb://host-a.example.com/share":      false,
		"custom://evil/payload":               false,
		"javascript:alert(1)":                 false,
		"http:":                               false,
	} {
		if got := External(o, link); got != want {
			t.Errorf("External(%q) = %v, want %v", link, got, want)
		}
	}
	if OriginOf("http://fyr.localhost:7777/auth/once#tok") != o {
		t.Fatal("origin of the once link")
	}
}

func TestAllowedExternalURIAndFileURI(t *testing.T) {
	for link, want := range map[string]bool{
		"https://example.com/a?b=1":      true,
		"http://fyr.localhost:7777/":     true,
		"mailto:user@example.com":        true,
		"file:///etc/passwd":             false,
		"ssh://host-a.example.com":       false,
		"smb://host-a.example.com/share": false,
		"javascript:void(0)":             false,
		"custom+app://open":              false,
		"http:":                          false,
		"":                               false,
	} {
		if got := AllowedExternalURI(link); got != want {
			t.Errorf("AllowedExternalURI(%q) = %v, want %v", link, got, want)
		}
	}
	if got := FileURI("/tmp/my logs/daemon #1%2.log"); got != "file:///tmp/my%20logs/daemon%20%231%252.log" {
		t.Fatalf("FileURI = %q", got)
	}
}

// a window the page asks for is Fyr's own when its
// link is a Fyr page or an empty, about:, data: or blob: one; every other
// link leaves for the default browser.
func TestChildWindowsAreFyrPagesOnly(t *testing.T) {
	o := "http://fyr.localhost:7777"
	for link, want := range map[string]bool{
		"http://fyr.localhost:7777/?preview=x":     true,
		"http://FYR.localhost:7777/api/previews/x": true,
		"about:blank":                         true,
		"blob:http://fyr.localhost:7777/123":  true,
		"https://github.com/meros/fyr/pull/1": false,
		"http://localhost:9999/":              false,
		"mailto:a@example.com":                false,
		"file:///etc/passwd":                  false,
		"ssh://host-a.example.com":            false,
		"smb://host-a.example.com/share":      false,
		"javascript:void(0)":                  false,
		"http:":                               false,
	} {
		if got := ChildWindow(o, link); got != want {
			t.Errorf("ChildWindow(%q) = %v, want %v", link, got, want)
		}
	}
}

func TestSigninAsksAtMostOncePerGap(t *testing.T) {
	var s Signin
	t0 := time.Now()
	if !s.Allow(t0) || s.Allow(t0.Add(10*time.Second)) || !s.Allow(t0.Add(31*time.Second)) {
		t.Fatal("one link, then none within 30 s, then one again")
	}
}

func TestPrefsKeepTheWindowSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr", "desktop.json")
	if p := LoadPrefs(path); p.Window != DefaultGeometry {
		t.Fatalf("no file: %+v", p)
	}
	left, top := 40, 60
	if err := (Prefs{Window: Geometry{Left: &left, Top: &top, Width: 900, Height: 700, Maximized: true}, Origin: "http://fyr.localhost:7777"}).Save(path); err != nil {
		t.Fatal(err)
	}
	if p := LoadPrefs(path); p.Window.Width != 900 || !p.Window.Maximized || p.Origin != "http://fyr.localhost:7777" || p.Window.Left == nil || *p.Window.Left != 40 || p.Window.Top == nil || *p.Window.Top != 60 {
		t.Fatalf("read back %+v", p)
	}
	(Prefs{Window: Geometry{Width: 10, Height: 10}}).Save(path)
	if p := LoadPrefs(path); p.Window != DefaultGeometry {
		t.Fatalf("a window too small to use: %+v", p)
	}
}

func TestOpenPathOpensTheThread(t *testing.T) {
	if p := OpenPath("IDBB/t_1"); p != "/?open=IDBB%2Ft_1" {
		t.Fatalf("path %s", p)
	}
	if OpenPath("") != "/" {
		t.Fatal("a push about no thread opens the inbox")
	}
}

func TestServiceStateAndEnsure(t *testing.T) {
	state := "LoadState=loaded\nActiveState=inactive\nUnitFileState=disabled"
	var calls []string
	s := Service{Run: func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		switch args[0] {
		case "show":
			return state, nil
		case "enable":
			state = strings.Replace(state, "disabled", "enabled", 1)
		case "start":
			state = strings.Replace(state, "inactive", "active", 1)
		}
		return "", nil
	}}
	if st := s.State(); !st.Installed || st.Running() || st.Words() != "Fyr is paused" {
		t.Fatalf("state %+v", st)
	}
	// NixOS: the module owns the unit; the app starts nothing.
	calls = nil
	if _, err := s.Ensure(true); err != nil || len(calls) != 1 {
		t.Fatalf("nixos %v %v", err, calls)
	}
	calls = nil
	st, err := s.Ensure(false)
	if err != nil || !st.Running() || !st.Enabled || st.Words() != "Fyr is running" {
		t.Fatalf("ensure %+v %v", st, err)
	}
	if strings.Join(calls, ";") != "show fyr.service -p LoadState,ActiveState,UnitFileState;enable fyr.service;start fyr.service;show fyr.service -p LoadState,ActiveState,UnitFileState" {
		t.Fatalf("calls %q", calls)
	}
	// Not installed: left to the install.
	state = "LoadState=not-found\nActiveState=inactive\nUnitFileState="
	calls = nil
	if st, _ := s.Ensure(false); st.Installed || len(calls) != 1 || st.Words() != "Fyr is not installed as a service" {
		t.Fatalf("not installed %+v %v", st, calls)
	}
	s.Run = func(...string) (string, error) { return "Access denied", errors.New("exit 1") }
	if err := s.Pause(); err == nil || !strings.Contains(err.Error(), "Access denied") {
		t.Fatalf("pause error %v", err)
	}
}

// The native device: it stores itself, reads its stream
// (empty lines are signs of life), and answers the page's bridge.
func TestDeviceFollowsItsStream(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "owner.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	known := map[string]bool{}
	var cookies []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/push/native":
			var b struct{ Endpoint, Device, Cookie string }
			json.NewDecoder(r.Body).Decode(&b)
			cookies = append(cookies, b.Cookie)
			if !known[b.Endpoint] {
				b.Endpoint = "native:e1"
				known[b.Endpoint] = true
			}
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "endpoint": b.Endpoint})
		case "/push/native/stream":
			if !known[r.URL.Query().Get("endpoint")] {
				w.WriteHeader(404)
				return
			}
			w.Write([]byte("\n" + `{"title":"Add login","body":"1 question · Which?","threadId":"t","host":"H","state":"asking"}` + "\n" +
				`{"type":"waiting","count":2,"working":1,"rows":[{"ref":"H/t","title":"Add login","move":"Answer","subject":"Which?"}]}` + "\n" +
				`{"type":"later","title":"a kind this app does not know","body":"x"}` + "\n"))
		case "/session/once":
			w.Write([]byte(`{"url":"http://fyr.localhost:7777/auth/once#tok"}`))
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	o := Owner{Socket: sock}

	if !errors.Is(o.Follow(context.Background(), "native:gone", Feed{}), ErrUnknown) {
		t.Fatal("an unknown device is ErrUnknown")
	}
	var ep string
	var off bool
	var got []Notice
	var waits []Waiting
	d := &Device{Owner: o, Name: "Fyr app on test",
		Load: func() (string, bool) { mu.Lock(); defer mu.Unlock(); return ep, off },
		Save: func(e string, o bool) { mu.Lock(); defer mu.Unlock(); ep, off = e, o },
		Show: func(n Notice) { mu.Lock(); defer mu.Unlock(); got = append(got, n) },
		Up:   func(bool) {}}
	if r, _ := d.Bridge([]byte(`{"op":"status"}`), nil); r.On {
		t.Fatal("not stored yet: off")
	}
	r, err := d.Bridge([]byte(`{"op":"on"}`), nil)
	if err != nil || !r.On || r.Endpoint != "native:e1" {
		t.Fatalf("on %+v %v", r, err)
	}
	if err := o.Follow(context.Background(), "native:e1", Feed{Show: d.Show, Waiting: func(w Waiting) { waits = append(waits, w) }}); err == nil || len(got) != 1 || got[0].Ref != "H/t" || got[0].State != "asking" {
		t.Fatalf("follow %v %+v", err, got)
	}
	// The window signed in: the device is stored again with its session, once.
	d.SignedIn("c1")
	d.SignedIn("c1")
	d.SignedIn("")
	if n := len(cookies); n != 2 || cookies[1] != "c1" {
		t.Fatalf("cookies %q", cookies)
	}
	if r, _ := d.Bridge([]byte(`{"op":"off"}`), nil); r.On || r.Endpoint != "native:e1" || !off {
		t.Fatalf("off, with a fyrd that knows no quiet device: %+v", r)
	}
	if r, _ := d.Bridge([]byte(`{"op":"status"}`), nil); r.On {
		t.Fatal("off stays off")
	}
	if len(waits) != 1 || waits[0].Count != 2 || waits[0].Rows[0].Move != "Answer" {
		t.Fatalf("waiting %+v", waits)
	}
	var closed string
	d.Bridge([]byte(`{"op":"clear","threadId":"t","state":"working"}`), func(id, st string) { closed = id + " " + st })
	if closed != "t working" {
		t.Fatalf("clear %q", closed)
	}
	if _, err := d.Bridge([]byte(`{"op":"nope"}`), nil); err == nil {
		t.Fatal("an unknown op")
	}
	if u, err := o.Once(); err != nil || u != "http://fyr.localhost:7777/auth/once#tok" {
		t.Fatalf("once %q %v", u, err)
	}
	if _, err := (Owner{Socket: filepath.Join(t.TempDir(), "none.sock")}).Once(); err == nil || !strings.Contains(err.Error(), "does not answer") || strings.Contains(err.Error(), "http://owner") {
		t.Fatalf("no fyrd: %v", err)
	}
}

// V0.desktop-open-links: the program gets the link as one argument, and no shell reads it.
func TestOpenWithGivesTheLinkAsOneArgument(t *testing.T) {
	dir := t.TempDir()
	prog, out := filepath.Join(dir, "open"), filepath.Join(dir, "out")
	script := "#!/bin/sh\nprintf '%s|%s' \"$#\" \"$1\" > '" + out + ".new'\nmv '" + out + ".new' '" + out + "'\n"
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	link := "https://example.com/?a=1&b=$(touch x) ;'\""
	if err := OpenWith(prog, link); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for end := time.Now().Add(10 * time.Second); got == nil && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		got, _ = os.ReadFile(out)
	}
	if want := "1|" + link; string(got) != want {
		t.Errorf("the program got %q, want %q", got, want)
	}
	if err := OpenWith(filepath.Join(dir, "missing"), link); err == nil {
		t.Error("a program that is not there gave no error, so the link would be lost")
	}
}
