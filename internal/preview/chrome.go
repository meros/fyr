// Package preview takes page screenshots for the show tool (SPEC 0.5
// V0.19) with one long-lived headless Chrome, driven over the DevTools
// protocol in pipe mode (fd 3 and 4, messages ending in NUL). It starts on
// the first shot and stops after Idle without one.
package preview

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/meros/fyr/internal/cdp"
	"github.com/meros/fyr/internal/proc"
)

// FindChrome returns the first Chrome or Chromium on PATH, else the macOS
// app's binary, or "". Chrome comes first here; the desktop window prefers
// Chromium (V0.cdp-client).
func FindChrome() string {
	return cdp.Find("google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium")
}

type Chrome struct {
	Bin  string
	Dir  string        // profile directory
	Idle time.Duration // stop after this long without a shot; default 5 min

	mu     sync.Mutex // one shot at a time keeps memory flat
	cmd    *exec.Cmd
	w      io.WriteCloser
	conn   *cdp.Conn
	events chan cdp.Msg
	timer  *time.Timer
	dead   chan struct{}
}

// closeTimeout bounds closing a shot's tab; a variable for the test.
var closeTimeout = 5 * time.Second

// errExited: Chrome's process ended, or its pipe did.
var errExited = errors.New("Chrome exited")

func (c *Chrome) start() error {
	os.MkdirAll(c.Dir, 0o700)
	cmd := exec.Command(c.Bin, "--headless=new", "--remote-debugging-pipe", "--no-first-run",
		"--no-default-browser-check", "--disable-gpu", "--hide-scrollbars", "--mute-audio",
		"--disable-extensions", "--user-data-dir="+c.Dir, "about:blank")
	proc.Group(cmd) // Close stops the whole tree
	rd, wr, err := cdp.Start(cmd)
	if err != nil {
		return err
	}
	events := make(chan cdp.Msg, 256)
	c.cmd, c.w, c.events = cmd, wr, events
	c.conn = cdp.New(rd, wr, func(m cdp.Msg) {
		select { // a shot reads the events it waits for; the rest are dropped
		case events <- m:
		default:
		}
	})
	c.dead = make(chan struct{})
	go func(dead chan struct{}) { cmd.Wait(); close(dead) }(c.dead)
	return nil
}

// call sends one command and returns its result; it ends when Chrome's
// process does, as well as when ctx does.
func (c *Chrome) call(ctx context.Context, session, method string, params any) (json.RawMessage, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func(dead chan struct{}) {
		select {
		case <-dead:
			cancel(errExited)
		case <-ctx.Done():
		}
	}(c.dead)
	r, err := c.conn.Call(ctx, session, method, params)
	if errors.Is(err, cdp.ErrClosed) || errors.Is(err, errExited) {
		return nil, errExited
	}
	return r, err
}

// Shoot loads url at width × height and returns a PNG. With full it
// captures the whole page.
func (c *Chrome) Shoot(ctx context.Context, url string, width, height int, full bool) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd == nil || isClosed(c.dead) {
		if err := c.start(); err != nil {
			return nil, err
		}
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	idle := c.Idle
	if idle == 0 {
		idle = 5 * time.Minute
	}
	defer func() { c.timer = time.AfterFunc(idle, c.Close) }()

	var t struct{ TargetID string }
	r, err := c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		return nil, err
	}
	json.Unmarshal(r, &t)
	defer func() {
		// Bounded: a Chrome that never answers must not hold c.mu, and so
		// every later shot, forever (V0.review-hangs (8)).
		cctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		c.call(cctx, "", "Target.closeTarget", map[string]any{"targetId": t.TargetID})
	}()
	var s struct{ SessionID string }
	if r, err = c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": t.TargetID, "flatten": true}); err != nil {
		return nil, err
	}
	json.Unmarshal(r, &s)
	mobile := width < 600
	scale := 1
	if mobile {
		scale = 2
	}
	if _, err := c.call(ctx, s.SessionID, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": height, "deviceScaleFactor": scale, "mobile": mobile}); err != nil {
		return nil, err
	}
	if _, err := c.call(ctx, s.SessionID, "Page.enable", map[string]any{}); err != nil {
		return nil, err
	}
	// Drop events from earlier shots, then navigate and wait for load.
	for len(c.events) > 0 {
		<-c.events
	}
	if _, err := c.call(ctx, s.SessionID, "Page.navigate", map[string]any{"url": url}); err != nil {
		return nil, err
	}
	loadWait := time.After(15 * time.Second)
wait:
	for {
		select {
		case ev := <-c.events:
			if ev.SessionID == s.SessionID && ev.Method == "Page.loadEventFired" {
				break wait
			}
		case <-loadWait:
			break wait // take what has rendered
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	time.Sleep(400 * time.Millisecond) // let fonts and late layout settle
	r, err = c.call(ctx, s.SessionID, "Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": full})
	if err != nil {
		return nil, err
	}
	var shot struct{ Data string }
	json.Unmarshal(r, &shot)
	return base64.StdEncoding.DecodeString(shot.Data)
}

// Close stops Chrome; the next shot starts it again.
func (c *Chrome) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd == nil {
		return
	}
	c.w.Close()
	proc.Kill(c.cmd)
	<-c.dead
	c.cmd = nil
}

func isClosed(ch chan struct{}) bool {
	if ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
