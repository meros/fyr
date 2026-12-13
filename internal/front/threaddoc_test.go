package front

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// V0.front-raw-threads: a host's state keeps each thread as the JSON the host
// sent, byte for byte: through load, the offline answers and the disk cache.
func TestFrontKeepsThreadsAsTheHostsJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := New(Options{CacheDir: dir}, []HostConfig{{Name: "one", URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	// A rev above 2^53 must survive exactly, as it did with UseNumber.
	t1 := `{"id":"t_1","rev":1765650000123456789,"title":"Acme","attention":{"state":"settled"},"tasks":[{"description":"go test ./..."}]}`
	t2 := `{"id":"t_2","rev":7,"attention":{"state":"working"}}`
	st, err := decodeState(strings.NewReader(`{"host":"host-a","threads":[` + t1 + `,` + t2 + `,{"rev":1}],"projects":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if st["host"] != "host-a" {
		t.Fatalf("env not decoded: %v", st["host"])
	}
	f.load(l, st)

	f.mu.Lock()
	d := l.raw["t_1"]
	n := len(l.raw)
	f.mu.Unlock()
	if n != 2 {
		t.Fatalf("%d threads kept, want 2 (a thread with no id is dropped)", n)
	}
	if string(d.b) != t1 || d.rev != 1765650000123456789 || d.state != "settled" {
		t.Fatalf("doc %q rev %d state %q", d.b, d.rev, d.state)
	}

	// Offline: the thread and the index come from the kept JSON.
	f.setOffline(l, nil)
	w := httptest.NewRecorder()
	f.cachedThread(w, l, "t_1")
	if strings.TrimSpace(w.Body.String()) != t1 {
		t.Fatalf("cached thread %s", w.Body)
	}
	w = httptest.NewRecorder()
	f.cachedState(w, httptest.NewRequest("GET", "/api/state?index=1", nil), l)
	var idx struct {
		Index []struct {
			ID    string      `json:"id"`
			Rev   json.Number `json:"rev"`
			State string      `json:"state"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &idx); err != nil || len(idx.Index) != 2 {
		t.Fatalf("index %s (%v)", w.Body, err)
	}
	for _, e := range idx.Index {
		if e.ID == "t_1" && (e.Rev.String() != "1765650000123456789" || e.State != "settled") {
			t.Fatalf("index entry %+v", e)
		}
	}

	// The cache file round-trips the same bytes into a new front.
	f.save(time.Now(), true)
	g := New(Options{CacheDir: dir}, []HostConfig{{Name: "one", URL: "http://127.0.0.1:1"}})
	m := g.all()[0]
	g.restore(m)
	if got := m.raw["t_1"]; got == nil || string(got.b) != t1 || got.rev != d.rev {
		t.Fatalf("restored %+v", got)
	}
}

// A frame with the same rev but new content (attention recomputed on the
// host's tick) still makes the cache file be written again.
func TestCacheSumSeesSameRevNewContent(t *testing.T) {
	_, a := newThreadDoc([]byte(`{"id":"t","rev":3,"attention":{"state":"working"}}`))
	_, b := newThreadDoc([]byte(`{"id":"t","rev":3,"attention":{"state":"blocked"}}`))
	if cacheSum(nil, map[string]*threadDoc{"t": a}) == cacheSum(nil, map[string]*threadDoc{"t": b}) {
		t.Fatal("same sum for different content")
	}
}
