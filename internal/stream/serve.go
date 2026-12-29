package stream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// PingEvery is how often a stream sends a ping. It is a
// named event, not an SSE comment, so a browser's EventSource sees it: the web
// client counts a stream silent for three pings as dead (a laptop that slept,
// a network switch, a NAT that forgot it) and opens a new one.
const PingEvery = 15 * time.Second

// coalesceEvery bounds how often a single thread is emitted per connection;
// tests may shorten it.
var coalesceEvery = 100 * time.Millisecond

// Serve writes a hub subscription as the SSE stream of the API: hello, then the frames, threads as merge patches against what this
// connection already has. The host and the front both use it.
func Serve(w http.ResponseWriter, r *http.Request, ch <-chan Frame, buildID string) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	hello, _ := json.Marshal(map[string]any{"now": time.Now().UTC(), "buildId": buildID})
	if _, err := fmt.Fprintf(w, "event: hello\ndata: %s\n\n", hello); err != nil {
		return
	}
	fl.Flush()
	ping := time.NewTicker(PingEvery)
	defer ping.Stop()
	// after the first whole thread, this connection gets merge patches
	// against what it already has; a thread goes out at most every 100 ms,
	// the newest version winning. The coalesce timer is armed lazily only
	// while pending is non-empty so idle streams do not wake 10x/s.
	sent := map[string]*Thread{}
	lastAt := map[string]time.Time{}
	pending := map[string]*Thread{}
	var flushTimer *time.Timer
	var flushC <-chan time.Time
	defer func() {
		if flushTimer != nil {
			flushTimer.Stop()
		}
	}()
	armFlush := func() {
		if flushC != nil {
			return
		}
		if flushTimer == nil {
			flushTimer = time.NewTimer(coalesceEvery)
		} else {
			flushTimer.Reset(coalesceEvery)
		}
		flushC = flushTimer.C
	}
	disarmFlush := func() {
		if flushC == nil {
			return
		}
		if !flushTimer.Stop() {
			select {
			case <-flushTimer.C:
			default:
			}
		}
		flushC = nil
	}
	sendThread := func(t *Thread) error {
		if t.decoded() == nil {
			_, err := fmt.Fprintf(w, "event: thread\ndata: %s\n\n", t.data)
			return err
		}
		key := t.key()
		var err error
		if prev, ok := sent[key]; ok {
			if out := t.patchFrom(prev); out != nil {
				_, err = fmt.Fprintf(w, "event: thread.patch\ndata: %s\n\n", out)
			} else {
				_, err = fmt.Fprintf(w, "event: thread\ndata: %s\n\n", t.data)
			}
		} else {
			_, err = fmt.Fprintf(w, "event: thread\ndata: %s\n\n", t.data)
		}
		if err != nil {
			return err
		}
		if t.evict() {
			delete(sent, key)
			delete(lastAt, key)
		} else {
			sent[key] = t
			lastAt[key] = time.Now()
		}
		return nil
	}
	flushPending := func() error {
		for id, t := range pending {
			delete(pending, id)
			if err := sendThread(t); err != nil {
				return err
			}
		}
		return nil
	}
	for {
		select {
		case f, ok := <-ch:
			if !ok {
				return // dropped as slow; the client reconnects
			}
			if f.Event == FrameThread {
				t := f.Thread
				if t == nil {
					t = newThread(f.Data, nil)
				}
				key := t.key()
				if last, ok := lastAt[key]; ok && time.Since(last) < coalesceEvery {
					pending[key] = t
					armFlush()
					continue
				}
				delete(pending, key)
				if len(pending) == 0 {
					disarmFlush()
				}
				if err := sendThread(t); err != nil {
					return
				}
				fl.Flush()
				continue
			}
			if f.Event == FrameMark { // nothing sent before it may come after it
				disarmFlush()
				if err := flushPending(); err != nil {
					return
				}
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", f.Event, f.Data); err != nil {
				return
			}
			fl.Flush()
		case <-flushC:
			flushC = nil
			if len(pending) == 0 {
				continue
			}
			if err := flushPending(); err != nil {
				return
			}
			fl.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, "event: ping\ndata: {}\n\n"); err != nil {
				return
			}
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}
