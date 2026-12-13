package stream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// PingEvery is how often a stream sends a ping (V0.stream-liveness). It is a
// named event, not an SSE comment, so a browser's EventSource sees it: the web
// client counts a stream silent for three pings as dead (a laptop that slept,
// a network switch, a NAT that forgot it) and opens a new one.
const PingEvery = 15 * time.Second

// Serve writes a hub subscription as the SSE stream of the API (V0.2,
// V0.38): hello, then the frames, threads as merge patches against what this
// connection already has. The host and the front (V0.51) both use it.
func Serve(w http.ResponseWriter, r *http.Request, ch <-chan Frame, buildID string) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	hello, _ := json.Marshal(map[string]any{"now": time.Now().UTC(), "buildId": buildID})
	fmt.Fprintf(w, "event: hello\ndata: %s\n\n", hello)
	fl.Flush()
	ping := time.NewTicker(PingEvery)
	defer ping.Stop()
	// V0.38: after the first whole thread, this connection gets merge patches
	// against what it already has; a thread goes out at most every 100 ms,
	// the newest version winning.
	sent := map[string]*Thread{}
	lastAt := map[string]time.Time{}
	pending := map[string]*Thread{}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	sendThread := func(t *Thread) {
		if t.decoded() == nil {
			fmt.Fprintf(w, "event: thread\ndata: %s\n\n", t.data)
			return
		}
		key := t.key()
		lastAt[key] = time.Now()
		if prev, ok := sent[key]; ok {
			if out := t.patchFrom(prev); out != nil {
				sent[key] = t
				fmt.Fprintf(w, "event: thread.patch\ndata: %s\n\n", out)
				return
			}
		}
		sent[key] = t
		fmt.Fprintf(w, "event: thread\ndata: %s\n\n", t.data)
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
				if time.Since(lastAt[key]) < 100*time.Millisecond {
					pending[key] = t
					continue
				}
				delete(pending, key)
				sendThread(t)
				fl.Flush()
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", f.Event, f.Data)
			fl.Flush()
		case <-tick.C:
			if len(pending) == 0 {
				continue
			}
			for id, t := range pending {
				delete(pending, id)
				sendThread(t)
			}
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, "event: ping\ndata: {}\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}
