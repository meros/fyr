// Package cdp is the one client of the Chrome DevTools protocol in pipe mode
// (V0.cdp-client): the browser reads commands on its fd 3 and writes answers
// and events on its fd 4, each message JSON ended by a NUL. No port is
// opened, so nothing else on the host can drive the browser. The screenshot
// tool (internal/preview) and the desktop window (internal/desktop) both
// speak it through Conn; what each does with a page stays in its package.
package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// Msg is one message either way. Sessions are flat (attached with flatten):
// a page's commands and events carry its sessionId.
type Msg struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ErrClosed says the browser's pipe ended or refused a write: the browser
// went away.
var ErrClosed = errors.New("the browser's pipe is closed")

// Conn is one browser's pipe: Call sends a command and waits for its answer,
// and events reach the handler New was given.
type Conn struct {
	wmu sync.Mutex
	w   io.Writer

	mu      sync.Mutex
	next    int64
	pending map[int64]chan Msg
	closed  bool

	events chan Msg
	done   chan struct{}
}

// New reads r until it ends and writes commands to w. Events reach onEvent
// (nil: they are dropped) one at a time, in order, on a goroutine of their
// own, so a handler may call Call; Done closes when r ends and the last event
// is handled.
func New(r io.Reader, w io.Writer, onEvent func(Msg)) *Conn {
	c := &Conn{w: w, pending: map[int64]chan Msg{}, events: make(chan Msg, 256), done: make(chan struct{})}
	go func() {
		defer close(c.done)
		for m := range c.events {
			if onEvent != nil {
				onEvent(m)
			}
		}
	}()
	go c.read(r)
	return c
}

// Done closes when the pipe ended and the last event was handled.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Pending is how many calls wait for an answer.
func (c *Conn) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

func (c *Conn) read(r io.Reader) {
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		b, err := br.ReadBytes(0)
		if len(b) > 1 {
			var m Msg
			if json.Unmarshal(b[:len(b)-1], &m) == nil {
				if m.ID != 0 {
					c.mu.Lock()
					ch := c.pending[m.ID]
					delete(c.pending, m.ID)
					c.mu.Unlock()
					if ch != nil {
						ch <- m
					}
				} else if m.Method != "" {
					c.events <- m
				}
			}
		}
		if err != nil {
			break
		}
	}
	c.mu.Lock()
	c.closed = true
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.events)
}

// Call sends one command (nil params: {}) and returns its result. It ends
// with ErrClosed when the pipe ends first, and with the context's cause when
// ctx ends first; a call that got no answer leaves no pending entry behind.
func (c *Conn) Call(ctx context.Context, session, method string, params any) (json.RawMessage, error) {
	p, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	if params == nil {
		p = []byte("{}")
	}
	ch := make(chan Msg, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	c.next++
	id := c.next
	c.pending[id] = ch
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	b, _ := json.Marshal(Msg{ID: id, Method: method, Params: p, SessionID: session})
	c.wmu.Lock()
	_, err = c.w.Write(append(b, 0))
	c.wmu.Unlock()
	if err != nil {
		forget()
		return nil, ErrClosed
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return nil, ErrClosed
		}
		if m.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		return m.Result, nil
	case <-ctx.Done():
		forget()
		return nil, fmt.Errorf("%s: %w", method, context.Cause(ctx))
	}
}

// Start starts cmd with the protocol's pipes as its fd 3 (commands in) and
// fd 4 (answers and events out), and returns this end of them: rd to read
// from (give it to New) and wr to write to. The child's ends are closed here
// once it started; on an error every end is closed.
func Start(cmd *exec.Cmd) (rd io.ReadCloser, wr io.WriteCloser, err error) {
	inR, inW, err := os.Pipe() // the browser reads fd 3
	if err != nil {
		return nil, nil, err
	}
	outR, outW, err := os.Pipe() // the browser writes fd 4
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, nil, err
	}
	cmd.ExtraFiles = []*os.File{inR, outW}
	if err := cmd.Start(); err != nil {
		for _, f := range []*os.File{inR, inW, outR, outW} {
			f.Close()
		}
		return nil, nil, err
	}
	inR.Close()
	outW.Close()
	return outR, inW, nil
}

// Find returns the first browser of order that is there, or "". An entry
// with a slash is a file path, found when it exists; any other is a command
// name looked up on PATH; an empty one is skipped. The order is the caller's:
// the screenshot tool tries Chrome first, the desktop window Chromium first.
func Find(order ...string) string {
	for _, e := range order {
		switch {
		case e == "":
		case strings.Contains(e, "/"):
			if _, err := os.Stat(e); err == nil {
				return e
			}
		default:
			if p, err := exec.LookPath(e); err == nil {
				return p
			}
		}
	}
	return ""
}
