package front

// V0.front-live-copy: a front answers a read of a linked host's state from its
// own copy.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// copyFront is a front that follows h over a peer link; passed counts the
// clients' state reads that reached h.
func copyFront(t *testing.T, h *listHost, profiles func() string) (f *Front, l *link, base string, passed *atomic.Int64) {
	t.Helper()
	passed = &atomic.Int64{}
	hu, _ := url.Parse(h.hs.URL)
	next := toURL(hu)
	host := newTestInstall(t, mustKey(t), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Client") != "" && r.URL.Path == "/api/state" {
			passed.Add(1)
		}
		if r.Header.Get("X-Test-Client") != "" && h.refuses.Load() {
			http.Error(w, `{"ok":false}`, http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/profiles" {
			fmt.Fprint(w, profiles())
			return
		}
		next.ServeHTTP(w, r)
	}))
	in := newTestInstall(t, mustKey(t), nil)
	linked(t, in, host)
	fs := newFront(t)
	v, _ := testFronts.Load(fs.URL)
	f = v.(*Front)
	f.UsePeerLink(host.key.ID(), "far", PeerEndpoint{ID: host.key.ID(), Addr: host.addr, Mesh: in.mesh})
	l = f.all()[0]
	return f, l, fs.URL, passed
}

func clientGet(t *testing.T, u string) (map[string]any, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("X-Test-Client", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil || resp.StatusCode != 200 {
		t.Fatalf("%s: %s %v", u, resp.Status, err)
	}
	return m, resp.Header
}

func TestALinkedHostsStateComesFromTheFrontsCopy(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	h.put("open", 1, "working")
	h.put("done", 1, "settled")
	f, l, base, passed := copyFront(t, h, func() string { return `[]` })
	eventually(t, "every thread", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return l.online && len(l.unread) == 0 && len(l.raw) == 2
	})
	state := base + "/api/h/" + testID("far") + "/state"
	clientGet(t, state+"?index=1") // the host takes this device
	passed.Store(0)
	idx, hdr := clientGet(t, state+"?index=1")
	if n := len(idx["index"].([]any)); n != 2 || idx["host"] != "far" {
		t.Errorf("index of %d threads, host %v", n, idx["host"])
	}
	if at := hdr.Get("X-Fyr-Read-At"); at != "" {
		t.Errorf("an online host's state is marked as read at %s", at)
	}
	b, _ := clientGet(t, state+"?only=threads&ids=open")
	if ts := b["threads"].([]any); len(ts) != 1 || b["host"] != nil || b["projects"] != nil {
		t.Errorf("a batch: %v", b)
	}
	if n := passed.Load(); n != 0 {
		t.Errorf("%d reads went on to the host", n)
	}
	// A thread the front does not know may be a new one: the host answers.
	clientGet(t, state+"?ids=open,newer")
	if passed.Load() != 1 {
		t.Error("a thread the front lacks was not asked of the host")
	}
}

// While the front still reads the settled threads, it answers for the ones it
// has, and the host for the rest.
func TestTheCopyAnswersOnlyForWhatItHasRead(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	h.wait = make(chan struct{})
	h.put("open", 1, "working")
	h.put("done", 1, "settled")
	f, l, _, _ := copyFront(t, h, func() string { return `[]` })
	eventually(t, "online", func() bool { return isOnline(f, l) })
	f.mu.Lock()
	l.takes = map[string]bool{noSignIn.ID: true}
	f.mu.Unlock()
	ask := func(q string) bool { return f.liveCopy(l, httptest.NewRequest("GET", "/api/state?"+q, nil)) }
	if ask("index=1") || ask("ids=open,done") || !ask("ids=open") {
		t.Errorf("before the settled thread: index %v, both %v, open %v; want only open", ask("index=1"), ask("ids=open,done"), ask("ids=open"))
	}
	close(h.wait)
	eventually(t, "the settled thread", func() bool { return ask("index=1") && ask("ids=open,done") })
	f.setOffline(l, nil)
	if ask("index=1") {
		t.Error("an offline host's state is not the live copy")
	}
}

// A login made outside Fyr has no frame: the read that finds it sends one.
func TestChangedProvidersReachTheClients(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	h.put("open", 1, "working")
	var mu sync.Mutex
	now, asked := `[{"id":"claude"}]`, 0
	f, l, base, _ := copyFront(t, h, func() string { mu.Lock(); defer mu.Unlock(); asked++; return now })
	eventually(t, "online", func() bool { return isOnline(f, l) })
	ch := f.hub.Subscribe()
	defer f.hub.Unsubscribe(ch)
	clientGet(t, base+"/api/h/"+testID("far")+"/state?index=1") // the host takes this device
	clientGet(t, base+"/api/h/"+testID("far")+"/state?index=1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		select {
		case fr := <-ch:
			if fr.Event != "profiles" {
				continue
			}
			if !strings.Contains(string(fr.Data), `"id":"claude"`) || !strings.Contains(string(fr.Data), testID("far")) {
				t.Fatalf("frame %s", fr.Data)
			}
			st, _ := clientGet(t, base+"/api/h/"+testID("far")+"/state?index=1")
			if fmt.Sprint(st["profiles"]) != "[map[id:claude]]" {
				t.Errorf("the copy has profiles %v", st["profiles"])
			}
			mu.Lock()
			defer mu.Unlock()
			if asked != 1 {
				t.Errorf("asked the host %d times within the gap", asked)
			}
			return
		case <-ctx.Done():
			t.Fatal("no profiles frame")
		}
	}
}

// V0.live-copy-device: who may read a host is the host's to say. The front
// answers for it only to a device the host has answered.
func TestTheFrontsCopyIsForDevicesTheHostTakes(t *testing.T) {
	t.Parallel()
	h := newListHost(t)
	h.put("open", 1, "working")
	f, l, base, passed := copyFront(t, h, func() string { return `[]` })
	h.refuses.Store(true) // the host does not know the device yet
	eventually(t, "every thread", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return l.online && len(l.unread) == 0 && len(l.raw) == 1
	})
	host := base + "/api/h/" + testID("far")
	code := func(path string) int {
		t.Helper()
		req, _ := http.NewRequest("GET", host+path, nil)
		req.Header.Set("X-Test-Client", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	step := func(what, path string, wantCode int, wantPassed int64) {
		t.Helper()
		if c := code(path); c != wantCode || passed.Load() != wantPassed {
			t.Errorf("%s: %d after %d reads at the host, want %d after %d", what, c, passed.Load(), wantCode, wantPassed)
		}
	}
	step("a device the host does not know", "/state?index=1", 401, 1)
	step("and again", "/state?index=1", 401, 2)
	h.refuses.Store(false)
	step("the host learned of it", "/state?index=1", 200, 3)
	step("from the copy now", "/state?ids=open", 200, 3)
	h.refuses.Store(true) // revoked there
	step("any call the host refuses", "/threads/open/events", 401, 3)
	step("ends the copy for it", "/state?index=1", 401, 4)
}
