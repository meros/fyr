package front

// V0.front-delta-sync: a front reads of a host what differs from what it holds.

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/meros/fyr/internal/stream"
)

// listHost is a host that lists its threads, and counts what is read of it.
type listHost struct {
	mu      sync.Mutex
	threads map[string]map[string]any
	old     bool // from before the index: its whole state, whatever is asked
	asked   []string
	whole   int
	refuses atomic.Bool   // it answers no client: it does not know the device
	failIDs int           // the answer to ?ids= from this one on breaks; 0: none
	breaks  chan struct{} // a read that breaks waits for it
	reads   int
	wait    chan struct{} // holds back the answers with settled threads
	frames  chan string   // what its stream sends after the hello
	hs      *httptest.Server
}

func newListHost(t *testing.T) *listHost {
	h := &listHost{threads: map[string]map[string]any{}}
	h.hs = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(func() { h.hs.CloseClientConnections(); h.hs.Close() })
	return h
}

func (h *listHost) put(id string, rev int, state string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.threads[id] = map[string]any{"id": id, "rev": rev, "title": fmt.Sprintf("%s at %d", id, rev), "attention": map[string]any{"state": state}}
}

func (h *listHost) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/stream" {
		fmt.Fprint(w, "event: hello\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		for {
			select {
			case fr := <-h.frames:
				fmt.Fprint(w, fr)
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	}
	if r.URL.Path == "/api/command" { // makes a thread; the test sends its frames
		h.put("made", 5, "working")
		w.Header().Set(stream.MarkHeader, "50")
		fmt.Fprint(w, `{"ok":true}`)
		return
	}
	q := r.URL.Query()
	h.mu.Lock()
	st := map[string]any{"host": "far", "hostId": testID("far"), "projects": []any{}}
	ts := []any{}
	settled := false
	switch {
	case !h.old && q.Get("index") == "1":
		idx := []any{}
		for id, t := range h.threads {
			idx = append(idx, map[string]any{"id": id, "rev": t["rev"], "state": t["attention"].(map[string]any)["state"]})
		}
		st["index"] = idx
	case !h.old && q.Has("ids"):
		h.reads++
		if h.failIDs > 0 && h.reads >= h.failIDs {
			h.mu.Unlock()
			<-h.breaks
			panic(http.ErrAbortHandler)
		}
		for _, id := range strings.Split(q.Get("ids"), ",") {
			h.asked = append(h.asked, id)
			if t := h.threads[id]; t != nil {
				ts = append(ts, t)
				settled = settled || t["attention"].(map[string]any)["state"] == "settled"
			}
		}
	default:
		h.whole++
		for _, t := range h.threads {
			ts = append(ts, t)
		}
	}
	st["threads"] = ts
	b, _ := json.Marshal(st)
	wait := h.wait
	h.mu.Unlock()
	if settled && wait != nil {
		select {
		case <-wait:
		case <-r.Context().Done():
		}
	}
	w.Write(b)
}

func (h *listHost) took() (asked []string, whole int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	asked, whole = h.asked, h.whole
	h.asked, h.whole = nil, 0
	slices.Sort(asked)
	return asked, whole
}

func deltaFront(t *testing.T, h *listHost) (*Front, *link) {
	t.Helper()
	fs := newFront(t, HostConfig{Name: "far", URL: h.hs.URL})
	v, _ := testFronts.Load(fs.URL)
	f := v.(*Front)
	return f, f.all()[0]
}

func titleOf(f *Front, l *link, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, _ := l.raw[id].m()["title"].(string)
	return s
}

func isOnline(f *Front, l *link) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return l.online
}

func TestFrontReadsOnlyWhatDiffers(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	for i := range 120 {
		h.put(fmt.Sprintf("s%03d", i), 1, "settled")
	}
	h.put("open", 1, "working")
	f, l := deltaFront(t, h)
	eventually(t, "all threads", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(l.raw) == 121 })
	if asked, whole := h.took(); len(asked) != 121 || whole != 0 {
		t.Errorf("read %d threads and the whole state %d times", len(asked), whole)
	}
	// The stream breaks; two changed and one is gone meanwhile.
	h.put("open", 2, "asking")
	h.put("s003", 1, "archived") // the same rev, another state
	h.mu.Lock()
	delete(h.threads, "s004")
	h.mu.Unlock()
	h.hs.CloseClientConnections()
	eventually(t, "the change", func() bool { return titleOf(f, l, "open") == "open at 2" })
	eventually(t, "the gone thread to go", func() bool { return titleOf(f, l, "s004") == "" })
	eventually(t, "the archived one", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return l.raw["s003"].state == "archived"
	})
	if asked, whole := h.took(); fmt.Sprint(asked) != "[open s003]" || whole != 0 {
		t.Errorf("read %v and the whole state %d times", asked, whole)
	}
}

// The open threads put the host online; the settled ones follow.
func TestFrontIsOnlineBeforeTheSettledThreads(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	h.wait = make(chan struct{})
	h.put("done", 1, "settled")
	h.put("open", 1, "asking")
	f, l := deltaFront(t, h)
	eventually(t, "online", func() bool { return isOnline(f, l) })
	if titleOf(f, l, "open") == "" || titleOf(f, l, "done") != "" {
		t.Errorf("online with open %q, settled %q", titleOf(f, l, "open"), titleOf(f, l, "done"))
	}
	close(h.wait)
	eventually(t, "the settled thread", func() bool { return titleOf(f, l, "done") != "" })
}

// A read that breaks goes on from what arrived.
func TestFrontKeepsWhatArrivedBeforeABreak(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	const n = 10 * deltaBatch
	for i := range n {
		h.put(fmt.Sprintf("s%04d", i), 1, "settled")
	}
	h.failIDs, h.breaks = 4, make(chan struct{}) // three batches arrive, then every open read breaks
	f, l := deltaFront(t, h)
	kept := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(l.raw) }
	eventually(t, "the first batches", func() bool { return kept() == 3*deltaBatch })
	f.mu.Lock()
	had := maps.Clone(l.raw)
	f.mu.Unlock()
	h.mu.Lock()
	h.failIDs, h.asked = 0, nil
	h.mu.Unlock()
	close(h.breaks)
	eventually(t, "every thread", func() bool { return kept() == n })
	asked, _ := h.took()
	for _, id := range asked {
		if had[id] != nil {
			t.Fatalf("%s was read again, with %d threads kept before the break", id, len(had))
		}
	}
}

// A host from before the index answers its whole state, once.
func TestFrontReadsAnOlderHostWhole(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	h.old = true
	h.put("a", 1, "settled")
	h.put("b", 1, "working")
	f, l := deltaFront(t, h)
	eventually(t, "both threads", func() bool { return titleOf(f, l, "a") != "" && titleOf(f, l, "b") != "" })
	if asked, whole := h.took(); len(asked) != 0 || whole != 1 {
		t.Errorf("read %v and the whole state %d times", asked, whole)
	}
}

// A thread that moved on the live stream while it was read keeps the newer copy;
// one that did not takes the host's, also with a lower rev.
func TestKeepReadAgainstTheLiveStream(t *testing.T) {
	t.Parallel()
	f := New(Options{}, []HostConfig{{URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	doc := func(id string, rev int) *threadDoc {
		_, d := newThreadDoc([]byte(fmt.Sprintf(`{"id":%q,"rev":%d}`, id, rev)))
		return d
	}
	was := map[string]*threadDoc{"live": doc("live", 1), "back": doc("back", 9)}
	l.raw = map[string]*threadDoc{"live": doc("live", 5), "back": was["back"]}
	f.keepRead(l, map[string]*threadDoc{"live": doc("live", 3), "back": doc("back", 2), "new": doc("new", 1)}, was, false)
	if l.raw["live"].rev != 5 || l.raw["back"].rev != 2 || l.raw["new"] == nil {
		t.Errorf("kept live %d, back %d, new %v", l.raw["live"].rev, l.raw["back"].rev, l.raw["new"])
	}
}
