package stream

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type errResponseWriter struct {
	hdr     http.Header
	failAt  int
	writes  int
	written strings.Builder
	mu      sync.Mutex
}

func (w *errResponseWriter) Header() http.Header {
	if w.hdr == nil {
		w.hdr = http.Header{}
	}
	return w.hdr
}

func (w *errResponseWriter) WriteHeader(int) {}

func (w *errResponseWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes++
	if w.writes >= w.failAt {
		return 0, errors.New("broken pipe")
	}
	w.written.Write(p)
	return len(p), nil
}

func (w *errResponseWriter) Flush() {}

func TestServeExitsImmediatelyOnWriteError(t *testing.T) {
	t.Parallel()
	// (1) Error on initial hello write.
	ch := make(chan Frame, 4)
	w1 := &errResponseWriter{failAt: 1}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Serve(w1, httptest.NewRequest("GET", "/api/stream", nil), ch, "b1")
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit on hello write error")
	}

	// (2) Error on subsequent frame write.
	ch2 := make(chan Frame, 4)
	w2 := &errResponseWriter{failAt: 2}
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		Serve(w2, httptest.NewRequest("GET", "/api/stream", nil), ch2, "b1")
	}()
	ch2 <- Frame{Event: FrameEvent, Data: []byte(`{"x":1}`)}
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit on frame write error")
	}
}

type pipeResponseWriter struct {
	hdr http.Header
	pw  *io.PipeWriter
}

func (w *pipeResponseWriter) Header() http.Header {
	if w.hdr == nil {
		w.hdr = http.Header{}
	}
	return w.hdr
}
func (w *pipeResponseWriter) WriteHeader(int) {}
func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	return w.pw.Write(p)
}
func (w *pipeResponseWriter) Flush() {}

func readSSEEvent(t *testing.T, br *bufio.Reader) (string, string) {
	t.Helper()
	var ev, data string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("readSSEEvent: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if ev != "" {
				return ev, data
			}
			continue
		}
		if s, ok := strings.CutPrefix(line, "event: "); ok {
			ev = s
		} else if s, ok := strings.CutPrefix(line, "data: "); ok {
			data = s
		}
	}
}

func TestServeEvictsArchivedAndDeletedThreads(t *testing.T) {
	old := coalesceEvery
	coalesceEvery = 30 * time.Millisecond
	t.Cleanup(func() { coalesceEvery = old })

	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewHub()
	ch := h.Subscribe()
	defer h.Unsubscribe(ch)

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pw.Close()
		Serve(&pipeResponseWriter{pw: pw}, httptest.NewRequest("GET", "/api/stream", nil).WithContext(ctx), ch, "b1")
	}()

	br := bufio.NewReader(pr)
	ev, _ := readSSEEvent(t, br)
	if ev != "hello" {
		t.Fatalf("first event = %q, want hello", ev)
	}

	big := strings.Repeat("x", 200)
	// First send of t1 -> full thread.
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":1,"title":"a","body":"`+big+`"}`))
	ev, _ = readSSEEvent(t, br)
	if ev != "thread" {
		t.Fatalf("rev 1 event = %q, want thread", ev)
	}

	time.Sleep(40 * time.Millisecond)
	// Second send of active t1 -> thread.patch (cached in sent).
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":2,"title":"b","body":"`+big+`"}`))
	ev, _ = readSSEEvent(t, br)
	if ev != "thread.patch" {
		t.Fatalf("rev 2 event = %q, want thread.patch", ev)
	}

	time.Sleep(40 * time.Millisecond)
	// Archiving t1 -> emits thread.patch and evicts t1 from sent and lastAt.
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":3,"title":"b","archivedAt":"2026-12-17T10:00:00Z","body":"`+big+`"}`))
	ev, _ = readSSEEvent(t, br)
	if ev != "thread.patch" {
		t.Fatalf("rev 3 (archive) event = %q, want thread.patch", ev)
	}

	// Immediate follow-up (e.g., unarchive) MUST emit full "thread" (proving sent was evicted)
	// and without waiting for coalesceEvery (proving lastAt was evicted).
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":4,"title":"c","body":"`+big+`"}`))
	ev, _ = readSSEEvent(t, br)
	if ev != "thread" {
		t.Fatalf("rev 4 after archive eviction = %q, want full thread", ev)
	}

	time.Sleep(40 * time.Millisecond)
	// Deleted thread also evicts sent and lastAt.
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":5,"deleted":true,"body":"`+big+`"}`))
	ev, _ = readSSEEvent(t, br)
	if ev != "thread.patch" {
		t.Fatalf("rev 5 (deleted) event = %q, want thread.patch", ev)
	}
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":6,"title":"d","body":"`+big+`"}`))
	ev, _ = readSSEEvent(t, br)
	if ev != "thread" {
		t.Fatalf("rev 6 after delete eviction = %q, want full thread", ev)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit on cancel")
	}
}

// V0.live-copy-own-write: a thread held back to spare the connection goes out
// before a mark that was sent after it.
func TestAMarkFollowsTheThreadsHeldBack(t *testing.T) {
	old := coalesceEvery
	coalesceEvery = time.Hour
	t.Cleanup(func() { coalesceEvery = old })

	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	h := NewHub()
	ch := h.Subscribe()
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":1}`))
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":2}`))
	first := h.Mark()
	if second := h.Mark(); second <= first {
		t.Errorf("mark %d after %d", second, first)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pw.Close()
		Serve(&pipeResponseWriter{pw: pw}, httptest.NewRequest("GET", "/api/stream", nil).WithContext(ctx), ch, "b1")
	}()
	br := bufio.NewReader(pr)
	var got []string
	for range 4 {
		ev, data := readSSEEvent(t, br)
		if strings.HasPrefix(ev, "thread") {
			ev = "thread"
			if strings.Contains(data, `"rev":2`) {
				ev = "thread 2"
			}
		}
		got = append(got, ev)
	}
	if s := strings.Join(got, ", "); s != "hello, thread, thread 2, mark" {
		t.Errorf("frames: %s", s)
	}
	cancel()
	pr.Close()
	<-done
}

func TestServeCoalescesWithLazyTimer(t *testing.T) {
	old := coalesceEvery
	coalesceEvery = 40 * time.Millisecond
	t.Cleanup(func() { coalesceEvery = old })

	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewHub()
	ch := h.Subscribe()
	defer h.Unsubscribe(ch)

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pw.Close()
		Serve(&pipeResponseWriter{pw: pw}, httptest.NewRequest("GET", "/api/stream", nil).WithContext(ctx), ch, "b1")
	}()

	br := bufio.NewReader(pr)
	if ev, _ := readSSEEvent(t, br); ev != "hello" {
		t.Fatalf("first event = %q, want hello", ev)
	}

	big := strings.Repeat("y", 200)
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":1,"title":"v1","body":"`+big+`"}`))
	if ev, _ := readSSEEvent(t, br); ev != "thread" {
		t.Fatalf("rev 1 = %q, want thread", ev)
	}
	// Two rapid updates within coalesceEvery: v2 is superseded by v3, flushed once by lazy timer.
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":2,"title":"v2","body":"`+big+`"}`))
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":3,"title":"v3","body":"`+big+`"}`))

	ev, data := readSSEEvent(t, br)
	if ev != "thread.patch" || !strings.Contains(data, `"v3"`) {
		t.Fatalf("coalesced event = %q %s, want thread.patch with v3", ev, data)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit on cancel")
	}
}
