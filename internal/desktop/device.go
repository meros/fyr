package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Device is this app as a native push device (as Fyr.app):
// it stores itself on the owner socket, follows its stream across fyrd's
// restarts and updates, and answers the page's fyrPush bridge (web/src/pwa.ts)
// so Settings → Notifications works in the window as on a phone: the bell,
// the test, hidden projects and finished threads.
type Device struct {
	Owner Owner
	Name  string // shown in Settings, "Fyr app on <host>"
	// Load and Save keep the endpoint and the off switch (Prefs).
	Load func() (endpoint string, off bool)
	Save func(endpoint string, off bool)
	// Show posts a push; Up says whether the stream is up.
	Show func(Notice)
	// Waiting hears what needs the owner (optional).
	Waiting func(Waiting)
	// Withdraw hears that what a notice was about is handled (optional).
	Withdraw func(notice string)
	Up       func(bool)

	mu   sync.Mutex
	wake chan struct{}
	stop context.CancelFunc // the current read
	sess string             // the window's session, as SignedIn last heard
	deaf bool               // fyrd is older and knows no quiet device
}

func (d *Device) poke() {
	d.mu.Lock()
	if d.wake == nil {
		d.wake = make(chan struct{}, 1)
	}
	w := d.wake
	d.mu.Unlock()
	select {
	case w <- struct{}{}:
	default:
	}
}

func (d *Device) waitWake(ctx context.Context, after time.Duration) {
	d.mu.Lock()
	if d.wake == nil {
		d.wake = make(chan struct{}, 1)
	}
	w := d.wake
	d.mu.Unlock()
	var t <-chan time.Time
	if after > 0 {
		t = time.After(after)
	}
	select {
	case <-ctx.Done():
	case <-w:
	case <-t:
	}
}

// Run keeps the stream open until ctx ends: it stores the device, reads,
// and starts again after a pause (1 s, doubling to 15 s) when fyrd restarts
// or forgets the device. While the owner has notifications off the device is a
// quiet one: the stream still says what waits. With a fyrd that knows none it
// waits for On.
func (d *Device) Run(ctx context.Context) {
	pause := time.Second
	for ctx.Err() == nil {
		ep, off := d.Load()
		d.mu.Lock()
		deaf := d.deaf
		d.mu.Unlock()
		if off && deaf {
			d.Up(d.Owner.Ping())
			d.waitWake(ctx, 15*time.Second)
			continue
		}
		start := time.Now()
		err := d.read(ctx, ep)
		d.Up(false)
		if errors.Is(err, ErrUnknown) {
			_, off := d.Load()
			d.Save("", off) // removed elsewhere: store a new device
		}
		if time.Since(start) > time.Minute {
			pause = time.Second
		}
		d.waitWake(ctx, pause)
		pause = min(pause*2, 15*time.Second)
	}
}

func (d *Device) register(ep string, quiet bool) (string, bool, error) {
	return d.Owner.Register(Registration{Endpoint: ep, Device: d.Name, Cookie: d.session(), Quiet: quiet})
}

func (d *Device) read(ctx context.Context, ep string) error {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.mu.Lock()
	d.stop = cancel // before the device is stored, so Off always ends this read
	d.mu.Unlock()
	_, off := d.Load()
	ep, quiet, err := d.register(ep, off)
	if err != nil {
		return err
	}
	if _, now := d.Load(); now != off || rctx.Err() != nil {
		return errors.New("notifications were turned on or off meanwhile")
	}
	d.Save(ep, off)
	if off && !quiet {
		d.setDeaf(true)
		return errors.New("this fyrd knows no quiet device")
	}
	return d.Owner.Follow(rctx, ep, Feed{Up: func() { d.Up(true) }, Waiting: d.Waiting, Withdraw: d.Withdraw, Show: func(n Notice) {
		if _, off := d.Load(); !off { // one that was on its way when they went off
			d.Show(n)
		}
	}})
}

func (d *Device) setDeaf(v bool) { d.mu.Lock(); d.deaf = v; d.mu.Unlock() }

// stopReading ends the current read; the next starts by itself.
func (d *Device) stopReading() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		d.stop()
	}
}

func (d *Device) session() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sess
}

// SignedIn stores the device again with the window's session when it is a new
// one. A device that is not stored now sends it when it is.
func (d *Device) SignedIn(cookie string) {
	d.mu.Lock()
	same := cookie == "" || cookie == d.sess
	if !same {
		d.sess = cookie
	}
	d.mu.Unlock()
	ep, off := d.Load()
	if same || ep == "" {
		return
	}
	if got, _, err := d.register(ep, off); err == nil && got != ep {
		d.Save(got, off)
		d.stopReading() // read the new one
	}
	// After an error the stream is down too, and its next start sends it.
}

// Reply is the bridge's answer to the page: { on, endpoint?, error? }.
type Reply struct {
	On       bool   `json:"on"`
	Endpoint string `json:"endpoint,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Bridge answers one fyrPush message from the page: {"op": "status" | "on"
// | "off" | "clear", …}. clear ({threadId, state}) closes a notification
// that no longer fits its thread, as the service worker's are closed
// (clearThreadNotification); close is how.
func (d *Device) Bridge(msg []byte, close func(threadID, state string)) (Reply, error) {
	var m struct{ Op, ThreadID, State string }
	if err := json.Unmarshal(msg, &m); err != nil {
		return Reply{}, err
	}
	ep, off := d.Load()
	switch m.Op {
	case "status":
		// A quiet device is named too: its list leaves out what the window hides.
		return Reply{On: !off && ep != "", Endpoint: ep}, nil
	case "on":
		ep, _, err := d.register(ep, false)
		if err != nil {
			return Reply{On: false, Error: err.Error()}, nil
		}
		d.Save(ep, false)
		d.poke()
		return Reply{On: true, Endpoint: ep}, nil
	case "off":
		d.Save(ep, true)
		if got, quiet, err := d.register(ep, true); err == nil && quiet {
			d.Save(got, true)
			if got != ep {
				d.stopReading()
			}
			return Reply{On: false}, nil // no endpoint: the page removes the one it is told
		}
		// An older fyrd: the page removes the device. Stop reading first, so the
		// read does not store it again after.
		d.setDeaf(true)
		d.stopReading()
		d.Save("", true)
		return Reply{On: false, Endpoint: ep}, nil
	case "clear":
		if (m.ThreadID != "" || m.State == "summary") && close != nil {
			close(m.ThreadID, m.State)
		}
		return Reply{On: !off && ep != ""}, nil
	}
	return Reply{}, errors.New("unknown op " + m.Op)
}

// RefHasThread reports whether a notification's ref is the thread id
// (`<host>/<id>` or the id alone).
func RefHasThread(ref, threadID string) bool {
	return ref == threadID || strings.HasSuffix(ref, "/"+threadID)
}
