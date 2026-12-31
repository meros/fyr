package desktop

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// pushFyrd is an owner socket with the native push contract (docs/API-v0.md,
// Native apps).
type pushFyrd struct {
	mu    sync.Mutex
	quiet bool // it knows quiet devices
	regs  []map[string]any
	acts  []map[string]any
	act   string // the answer to a press
	code  int
	lines chan string
}

func (f *pushFyrd) start(t *testing.T) Owner {
	t.Helper()
	f.lines = make(chan string, 8)
	sock := filepath.Join(t.TempDir(), "owner.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		switch r.URL.Path {
		case "/push/native":
			json.NewDecoder(r.Body).Decode(&m)
			f.mu.Lock()
			f.regs = append(f.regs, m)
			out := map[string]any{"ok": true, "endpoint": "native:e1", "signedIn": true}
			if f.quiet {
				out["quiet"] = m["quiet"] == true
			}
			f.mu.Unlock()
			json.NewEncoder(w).Encode(out)
		case "/push/native/stream":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			for {
				select {
				case <-r.Context().Done():
					return
				case l := <-f.lines:
					w.Write([]byte(l + "\n"))
					w.(http.Flusher).Flush()
				}
			}
		case "/push/native/act":
			json.NewDecoder(r.Body).Decode(&m)
			f.mu.Lock()
			f.acts = append(f.acts, m)
			code, body := f.code, f.act
			f.mu.Unlock()
			w.WriteHeader(code)
			w.Write([]byte(body))
		default:
			w.WriteHeader(200)
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return Owner{Socket: sock}
}

func (f *pushFyrd) registered(i int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 {
		i += len(f.regs)
	}
	if i < 0 || i >= len(f.regs) {
		return nil
	}
	return f.regs[i]
}

type testDevice struct {
	*Device
	mu    sync.Mutex
	ep    string
	off   bool
	shown chan Notice
	wait  chan Waiting
	gone  chan string
	up    chan bool
}

func newTestDevice(o Owner) *testDevice {
	d := &testDevice{shown: make(chan Notice, 8), wait: make(chan Waiting, 8), gone: make(chan string, 8), up: make(chan bool, 64)}
	d.Device = &Device{Owner: o, Name: "x",
		Load:     func() (string, bool) { d.mu.Lock(); defer d.mu.Unlock(); return d.ep, d.off },
		Save:     func(e string, off bool) { d.mu.Lock(); defer d.mu.Unlock(); d.ep, d.off = e, off },
		Show:     func(n Notice) { d.shown <- n },
		Waiting:  func(w Waiting) { d.wait <- w },
		Withdraw: func(s string) { d.gone <- s },
		Up:       func(b bool) { d.up <- b }}
	return d
}

func take[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("no %s", what)
		panic("")
	}
}

const (
	lineAsk      = `{"title":"Add login","body":"Which?","threadId":"t","host":"H","state":"asking","notice":"n1","actions":[{"id":"answer1","label":"Tabs","role":"answer","suggested":true}],"reply":{"placeholder":"Your answer"},"complete":true,"private":"Something waits for you"}`
	lineWaiting  = `{"type":"waiting","count":3,"working":1,"rows":[]}`
	lineWithdraw = `{"type":"withdraw","notice":"n1","ref":"H/t"}`
)

func TestDeviceTakesOffers(t *testing.T) {
	f := &pushFyrd{quiet: true}
	d := newTestDevice(f.start(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	f.lines <- lineAsk
	n := take(t, d.shown, "notice")
	if n.ID != "n1" || n.Ref != "H/t" || !n.Complete || n.Private == "" || n.Reply == nil || n.Reply.Placeholder != "Your answer" || len(n.Actions) != 1 || n.Actions[0] != (Action{"answer1", "Tabs", "answer"}) {
		t.Fatalf("%+v", n)
	}
	f.lines <- lineWithdraw
	if s := take(t, d.gone, "withdraw"); s != "n1" {
		t.Fatal(s)
	}
	if r := f.registered(0); r["offers"] != float64(1) || r["quiet"] != nil {
		t.Fatalf("%v", r)
	}
}

// With notifications off the list and quick entry go on (V0.native-quiet-device).
func TestDeviceWithNotificationsOffKeepsItsList(t *testing.T) {
	f := &pushFyrd{quiet: true}
	d := newTestDevice(f.start(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	if !take(t, d.up, "stream") {
		t.Fatal("down")
	}
	r, _ := d.Bridge([]byte(`{"op":"off"}`), nil)
	if r.On || r.Endpoint != "" { // the page removes the device it names
		t.Fatalf("off %+v", r)
	}
	if m := f.registered(-1); m["quiet"] != true || m["endpoint"] != "native:e1" {
		t.Fatalf("%v", m)
	}
	f.lines <- lineAsk // one that was on its way
	f.lines <- lineWaiting
	if w := take(t, d.wait, "list"); w.Count != 3 || len(d.shown) != 0 {
		t.Fatalf("%+v, %d shown", w, len(d.shown))
	}
	if r, _ = d.Bridge([]byte(`{"op":"status"}`), nil); r.On || r.Endpoint != "native:e1" {
		t.Fatalf("status %+v", r)
	}
	if r, _ = d.Bridge([]byte(`{"op":"on"}`), nil); !r.On || f.registered(-1)["quiet"] != nil {
		t.Fatalf("on %+v", r)
	}
	f.lines <- lineAsk
	take(t, d.shown, "notice")
}

func TestDeviceOffOnAnOlderFyrd(t *testing.T) {
	f := &pushFyrd{}
	d := newTestDevice(f.start(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	take(t, d.up, "stream")
	if r, _ := d.Bridge([]byte(`{"op":"off"}`), nil); r.On || r.Endpoint != "native:e1" {
		t.Fatalf("the page removes it, as before: %+v", r)
	}
	if ep, off := d.Load(); !off || ep != "" {
		t.Fatalf("%q %v", ep, off)
	}
}

func TestAPressOnTheOwnerSocket(t *testing.T) {
	f := &pushFyrd{code: 200, act: `{"ok":false,"code":"changed","word":"The branch has newer commits"}`}
	o := f.start(t)
	r, err := o.Act("native:e1", "n1", "reply", "tabs", "c1")
	if err != nil || r != (Pressed{"changed", "The branch has newer commits"}) {
		t.Fatalf("%+v %v", r, err)
	}
	m := f.acts[0]
	if m["endpoint"] != "native:e1" || m["notice"] != "n1" || m["action"] != "reply" || m["text"] != "tabs" || m["commandId"] != "c1" {
		t.Fatalf("%v", m)
	}
	f.code, f.act = 404, `{"error":"no such native device"}`
	if r, err := o.Act("native:gone", "n1", "merge", "", "c2"); err != nil || r.Code != "changed" || r.Word == "" {
		t.Fatalf("an app fyrd no longer knows opens Fyr: %+v %v", r, err)
	}
	f.code, f.act = 200, `nonsense`
	if _, err := o.Act("native:e1", "n1", "merge", "", "c3"); err == nil {
		t.Fatal("no answer is an error")
	}
}
