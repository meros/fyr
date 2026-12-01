package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// browser is the other end of a Conn: it sees each command and may answer.
type browser struct {
	in  *bufio.Reader
	out io.WriteCloser
}

func pair(t *testing.T, onEvent func(Msg)) (*Conn, *browser) {
	appR, brW := io.Pipe()
	brR, appW := io.Pipe()
	t.Cleanup(func() { brW.Close(); appW.Close() })
	return New(appR, appW, onEvent), &browser{in: bufio.NewReader(brR), out: brW}
}

func (b *browser) next(t *testing.T) Msg {
	t.Helper()
	raw, err := b.in.ReadBytes(0)
	if err != nil {
		t.Fatal(err)
	}
	var m Msg
	if err := json.Unmarshal(raw[:len(raw)-1], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (b *browser) write(s string) { b.out.Write(append([]byte(s), 0)) }

// V0.cdp-client: a call carries its session and params ({} for nil) and
// returns its answer's result; an error answer is the call's error.
func TestCallAnswers(t *testing.T) {
	c, b := pair(t, nil)
	type res struct {
		r   json.RawMessage
		err error
	}
	got := make(chan res, 1)
	go func() {
		r, err := c.Call(context.Background(), "s1", "Page.navigate", nil)
		got <- res{r, err}
	}()
	m := b.next(t)
	if m.Method != "Page.navigate" || m.SessionID != "s1" || string(m.Params) != "{}" {
		t.Fatalf("sent %+v", m)
	}
	b.write(`{"id":` + string(must(json.Marshal(m.ID))) + `,"result":{"ok":1}}`)
	if r := <-got; r.err != nil || string(r.r) != `{"ok":1}` {
		t.Fatalf("got %s, %v", r.r, r.err)
	}
	go func() {
		r, err := c.Call(context.Background(), "", "Browser.close", map[string]any{})
		got <- res{r, err}
	}()
	m = b.next(t)
	b.write(`{"id":` + string(must(json.Marshal(m.ID))) + `,"error":{"code":-1,"message":"nope"}}`)
	if r := <-got; r.err == nil || r.err.Error() != "Browser.close: nope" {
		t.Fatalf("error %v", r.err)
	}
}

// Events reach the handler in order; Done closes when the pipe ends, and a
// call that waits then ends with ErrClosed, as does one made after.
func TestEventsAndClose(t *testing.T) {
	var seen []string
	c, b := pair(t, func(m Msg) { seen = append(seen, m.Method) })
	b.write(`{"method":"A","params":{}}`)
	b.write(`{"method":"B","params":{}}`)
	errc := make(chan error, 1)
	go func() {
		_, err := c.Call(context.Background(), "", "X", nil)
		errc <- err
	}()
	b.next(t)
	b.out.Close()
	if err := <-errc; !errors.Is(err, ErrClosed) {
		t.Fatalf("waiting call: %v", err)
	}
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("Done never closed")
	}
	if len(seen) != 2 || seen[0] != "A" || seen[1] != "B" {
		t.Fatalf("events %v", seen)
	}
	if _, err := c.Call(context.Background(), "", "Y", nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("call after close: %v", err)
	}
}

// A call whose context ends leaves no pending entry, and says why.
func TestCallContextEnds(t *testing.T) {
	c, b := pair(t, nil)
	go func() {
		for {
			if _, err := b.in.ReadBytes(0); err != nil {
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Call(ctx, "", "Target.closeTarget", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if n := c.Pending(); n != 0 {
		t.Fatalf("%d pending", n)
	}
}

// Find takes the caller's order: a path when it exists, a name on PATH.
func TestFindOrder(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"chromium", "google-chrome"} {
		os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\n"), 0o755)
	}
	t.Setenv("PATH", dir)
	if got := Find("google-chrome", "chromium"); got != filepath.Join(dir, "google-chrome") {
		t.Fatalf("chrome first: %s", got)
	}
	if got := Find("chromium", "google-chrome"); got != filepath.Join(dir, "chromium") {
		t.Fatalf("chromium first: %s", got)
	}
	built := filepath.Join(dir, "built")
	os.WriteFile(built, nil, 0o644)
	if got := Find("", filepath.Join(dir, "missing"), built, "chromium"); got != built {
		t.Fatalf("path: %s", got)
	}
	if got := Find("nothing-here"); got != "" {
		t.Fatalf("none: %s", got)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
