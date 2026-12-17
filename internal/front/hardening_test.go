package front

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/pipe"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/store"
)

// Regression test: catchUpGroupsLocked and projectGroupSave/Delete must never
// share a mutable map across f.mu.Unlock() with saveProjectGroups.
func TestProjectGroupsConcurrentSaveAndCatchUp(t *testing.T) {
	t.Parallel()
	kv := &memKV{}
	f := New(Options{Store: kv}, []HostConfig{{Name: "host-a", URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				id := fmt.Sprintf("g_race_%d_%d", i, j)
				now := time.Now().UTC().Add(time.Duration(j) * time.Millisecond)
				f.mu.Lock()
				if l.env == nil {
					l.env = map[string]any{}
				}
				l.env["projectGroups"] = []map[string]any{{
					"id":        id,
					"name":      "Group " + id,
					"updatedAt": now.Format(time.RFC3339Nano),
				}}
				f.catchUpGroupsLocked(l)
				f.mu.Unlock()

				w := httptest.NewRecorder()
				r := httptest.NewRequest("POST", "/api/front/command", nil)
				f.projectGroupSaveCommand(w, r, fmt.Sprintf("cmd-%d-%d", i, j), map[string]any{
					"id":   id,
					"name": "Updated " + id,
				})
			}
		}()
	}
	wg.Wait()
	cancel()
	<-done

	raw, _ := kv.GetKV(projectGroupsKey)
	if raw == "" {
		t.Fatal("expected project groups persisted in KV store")
	}
	var saved []core.ProjectGroup
	if err := json.Unmarshal([]byte(raw), &saved); err != nil || len(saved) == 0 {
		t.Fatalf("saved groups: err=%v len=%d", err, len(saved))
	}
}

// Regression test: take() marks the host dirty so thread updates persist to
// disk, and saveIdle refreshes an online unchanged host's savedAt even when
// dirty is false.
func TestCacheTakeDirtyAndSaveIdle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := New(Options{CacheDir: dir}, []HostConfig{{Name: "host-a", URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	path := filepath.Join(dir, "host-a.json")

	f.mu.Lock()
	l.online = true
	f.mu.Unlock()

	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	f.take(l, map[string]any{"id": "t_1", "rev": int64(1), "title": "first"})
	f.save(t0, false)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cache file not written after take(): %v", err)
	}
	if !strings.Contains(string(b), `"first"`) {
		t.Fatalf("cache file missing thread from take(): %s", b)
	}

	// Second SSE update via take() must also set dirty=true and persist after saveGap.
	f.take(l, map[string]any{"id": "t_1", "rev": int64(2), "title": "second"})
	t1 := t0.Add(saveGap)
	f.save(t1, false)
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"second"`) {
		t.Fatalf("cache file missing second update from take(): %s", b)
	}

	// No changes (dirty == false), before saveIdle: must not rewrite.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.save(t1.Add(time.Minute), false)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("unchanged host was rewritten before saveIdle")
	}

	// Still no changes (dirty == false), once saveIdle elapses while online:
	// must rewrite with updated savedAt.
	t2 := t1.Add(saveIdle)
	f.save(t2, false)
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("online host was not rewritten at saveIdle: %v", err)
	}
	var cf cacheFile
	if err := json.Unmarshal(b, &cf); err != nil {
		t.Fatal(err)
	}
	if !cf.SavedAt.Equal(t2) {
		t.Fatalf("savedAt = %v, want %v", cf.SavedAt, t2)
	}
}

// Regression test: frontCommand deduplicates concurrent in-flight retries by
// commandID, preserves non-200 HTTP status codes on replay, and uses bounded
// FIFO eviction rather than wiping all receipts.
func TestFrontCommandInflightDedupeStatusReplayAndBoundedEviction(t *testing.T) {
	t.Parallel()
	f := New(Options{}, nil)

	// 1. In-flight singleflight deduplication.
	started := make(chan struct{})
	release := make(chan struct{})
	var runs atomic.Int32
	runSlow := func() (int, api.Reply) {
		if runs.Add(1) == 1 {
			close(started)
			<-release
		}
		return http.StatusCreated, api.Reply{OK: true, Status: http.StatusCreated, Result: map[string]any{"once": true}}
	}

	w1, w2 := httptest.NewRecorder(), httptest.NewRecorder()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		f.frontCommand(w1, httptest.NewRequest("POST", "/api/front/command", nil), "slow-1", runSlow)
	}()
	<-started
	go func() {
		defer wg.Done()
		f.frontCommand(w2, httptest.NewRequest("POST", "/api/front/command", nil), "slow-1", runSlow)
	}()
	// Wait briefly until the second caller is queued on inflight.
	eventually(t, "second caller waiting on inflight", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.inflight["slow-1"] != nil
	})
	close(release)
	wg.Wait()
	if got := runs.Load(); got != 1 {
		t.Fatalf("slow command ran %d times, want 1", got)
	}
	if w1.Code != http.StatusCreated || w2.Code != http.StatusCreated {
		t.Fatalf("in-flight codes: w1=%d w2=%d, want %d", w1.Code, w2.Code, http.StatusCreated)
	}

	// 2. Cached non-200 status replay preserves HTTP status (not hardcoded 200).
	var errRuns atomic.Int32
	runConflict := func() (int, api.Reply) {
		errRuns.Add(1)
		return http.StatusConflict, api.Reply{Error: "already deleted", Status: http.StatusConflict}
	}
	wc1 := httptest.NewRecorder()
	f.frontCommand(wc1, httptest.NewRequest("POST", "/api/front/command", nil), "conflict-1", runConflict)
	wc2 := httptest.NewRecorder()
	f.frontCommand(wc2, httptest.NewRequest("POST", "/api/front/command", nil), "conflict-1", runConflict)
	if errRuns.Load() != 1 {
		t.Fatalf("conflict command ran %d times, want 1", errRuns.Load())
	}
	if wc1.Code != http.StatusConflict || wc2.Code != http.StatusConflict {
		t.Fatalf("conflict replay status: first=%d replay=%d, want 409", wc1.Code, wc2.Code)
	}

	// 3. Bounded FIFO eviction keeps recent receipts instead of clearing all.
	f2 := New(Options{}, nil)
	for i := 0; i < maxReceipts+10; i++ {
		id := fmt.Sprintf("cmd-%03d", i)
		w := httptest.NewRecorder()
		f2.frontCommand(w, httptest.NewRequest("POST", "/api/front/command", nil), id, func() (int, api.Reply) {
			return http.StatusOK, api.Reply{OK: true, Status: http.StatusOK, Result: map[string]any{"i": i}}
		})
	}
	// Oldest (cmd-000) was evicted -> runs again.
	var reRan atomic.Int32
	wOld := httptest.NewRecorder()
	f2.frontCommand(wOld, httptest.NewRequest("POST", "/api/front/command", nil), "cmd-000", func() (int, api.Reply) {
		reRan.Add(1)
		return http.StatusOK, api.Reply{OK: true, Status: http.StatusOK}
	})
	if reRan.Load() != 1 {
		t.Fatal("expected oldest evicted command to run again")
	}
	// Recent (cmd-264) is still in the ring -> replayed without re-running.
	var recentRan atomic.Int32
	wRecent := httptest.NewRecorder()
	recentID := fmt.Sprintf("cmd-%03d", maxReceipts+8)
	f2.frontCommand(wRecent, httptest.NewRequest("POST", "/api/front/command", nil), recentID, func() (int, api.Reply) {
		recentRan.Add(1)
		return http.StatusOK, api.Reply{OK: true, Status: http.StatusOK}
	})
	if recentRan.Load() != 0 {
		t.Fatalf("recent receipt %s was unexpectedly evicted", recentID)
	}
}

// Regression test: projectlink, projectgroups, hostorder, hostmarks, and
// forward all propagate the caller's device:<id> principal and X-Fyr: 1.
func TestDeviceActorPropagationOnFrontCommandsAndForward(t *testing.T) {
	t.Parallel()
	const hostID = "HOST-AAAA-AAAA-AAAA"
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	eng := engine.New(st)
	projRep := eng.Command(api.Cmd{CommandID: "p1", Action: core.KindProjectCreate, Args: core.Args{"name": "acme"}})
	if !projRep.OK {
		t.Fatalf("project create: %+v", projRep)
	}
	projID, _ := projRep.Result.(map[string]any)["id"].(string)
	thRep := eng.Command(api.Cmd{CommandID: "t1", Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "hi", "profile": "claude"}})
	if !thRep.OK {
		t.Fatalf("thread create: %+v", thRep)
	}

	devServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	}))
	t.Cleanup(func() { devServer.CloseClientConnections(); devServer.Close() })
	devPort := devServer.Listener.Addr().(*net.TCPAddr).Port
	eng.LeftoverDeps.ThreadPorts = func(thread string) []int {
		if thread == thRep.ThreadID {
			return []int{devPort}
		}
		return nil
	}

	var mu sync.Mutex
	var recorded []seenReq
	hostSrv := &server.Server{Engine: eng, BuildID: "host-build", Host: "host-a", ID: hostID}
	inner := hostSrv.PipeHandler()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		recorded = append(recorded, seenReq{r.Method, r.URL.Path, r.Host, r.Header.Clone()})
		mu.Unlock()
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { hs.CloseClientConnections(); hs.Close() })
	mark := func() int { mu.Lock(); defer mu.Unlock(); return len(recorded) }
	since := func(n int) []seenReq { mu.Lock(); defer mu.Unlock(); return append([]seenReq(nil), recorded[n:]...) }

	authStore, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	token, dev := authStore.Mint(session.HowTailnet, "test-device")
	cookie := &http.Cookie{Name: session.Cookie, Value: token}

	f := New(Options{
		ID:           "FRNT-0000-0000-0000",
		Name:         "front",
		Auth:         authStore,
		Store:        &memKV{},
		ForwardPorts: []int{7460},
		MinBackoff:   50 * time.Millisecond,
	}, []HostConfig{{Name: "host-a", URL: hs.URL}})
	ctx, cancel := context.WithCancel(context.Background())
	go f.Run(ctx)
	fs := httptest.NewServer(f.Handler())
	fwd := httptest.NewServer(f.ForwardHandler(7460))
	t.Cleanup(func() {
		cancel()
		fs.CloseClientConnections()
		fs.Close()
		fwd.CloseClientConnections()
		fwd.Close()
	})
	eventually(t, "host online", func() bool {
		l := f.byID(hostID)
		if l == nil {
			return false
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return l.online && len(l.projects) > 0
	})

	doCmd := func(body string) *http.Response {
		req, _ := http.NewRequest("POST", fs.URL+"/api/front/command", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Fyr", "1")
		req.Header.Set("Origin", fs.URL)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	assertDeviceAndXFyr := func(label string, reqs []seenReq, wantPath string) {
		t.Helper()
		found := false
		for _, s := range reqs {
			if s.path != wantPath {
				continue
			}
			found = true
			if s.h.Get("X-Fyr") != "1" {
				t.Errorf("%s (%s): missing X-Fyr: 1", label, wantPath)
			}
			p, err := principal.Parse(s.h.Get(principal.Header))
			if err != nil || p.Kind != principal.KindDevice || p.ID != dev.ID {
				t.Errorf("%s (%s): Fyr-Actor=%q (%+v, err=%v), want device %s", label, wantPath, s.h.Get(principal.Header), p, err, dev.ID)
			}
		}
		if !found {
			t.Errorf("%s: host never received %s (saw %d requests)", label, wantPath, len(reqs))
		}
	}

	// projectUnlink (exercises projectlink.go hostCommand)
	before := mark()
	if resp := doCmd(`{"commandId":"u1","action":"front.projectUnlink","args":{"ref":"` + hostID + `/` + projID + `"}}`); resp.StatusCode != 200 {
		t.Fatalf("projectUnlink: %d", resp.StatusCode)
	}
	assertDeviceAndXFyr("projectUnlink", since(before), "/api/command")

	// projectGroupSave (exercises projectgroups.go pushGroups)
	before = mark()
	if resp := doCmd(`{"commandId":"g1","action":"front.projectGroupSave","args":{"id":"g_acme","name":"Acme"}}`); resp.StatusCode != 200 {
		t.Fatalf("projectGroupSave: %d", resp.StatusCode)
	}
	assertDeviceAndXFyr("projectGroupSave", since(before), "/api/command")

	// hostOrder (exercises hostorder.go pushOrder)
	before = mark()
	if resp := doCmd(`{"commandId":"ho1","action":"front.hostOrder","args":{"ids":["` + hostID + `"]}}`); resp.StatusCode != 200 {
		t.Fatalf("hostOrder: %d", resp.StatusCode)
	}
	assertDeviceAndXFyr("hostOrder", since(before), "/api/command")

	// hostMark (exercises hostmarks.go pushMarks)
	before = mark()
	if resp := doCmd(`{"commandId":"hm1","action":"front.hostMark","args":{"id":"` + hostID + `","icon":"server","color":"blue"}}`); resp.StatusCode != 200 {
		t.Fatalf("hostMark: %d", resp.StatusCode)
	}
	assertDeviceAndXFyr("hostMark", since(before), "/api/command")

	// forward (exercises forward.go dialForward -> X-Fyr: 1 + device principal)
	grantBody, _ := json.Marshal(map[string]any{"host": hostID, "threadId": thRep.ThreadID, "port": devPort})
	greq, _ := http.NewRequest("POST", fs.URL+"/api/front/forward", bytes.NewReader(grantBody))
	greq.Header.Set("Content-Type", "application/json")
	greq.Header.Set("X-Fyr", "1")
	greq.Header.Set("Origin", fs.URL)
	greq.AddCookie(cookie)
	gresp, err := http.DefaultClient.Do(greq)
	if err != nil {
		t.Fatal(err)
	}
	gresp.Body.Close()
	if gresp.StatusCode != 200 {
		t.Fatalf("forward grant: %d", gresp.StatusCode)
	}

	before = mark()
	freq, _ := http.NewRequest("GET", fwd.URL+"/", nil)
	freq.AddCookie(cookie)
	fresp, err := http.DefaultClient.Do(freq)
	if err != nil {
		t.Fatal(err)
	}
	fresp.Body.Close()
	if fresp.StatusCode != 200 {
		t.Fatalf("forwarded GET: %d", fresp.StatusCode)
	}
	assertDeviceAndXFyr("dialForward", since(before), fmt.Sprintf("/api/threads/%s/forward/%d", thRep.ThreadID, devPort))
}

// Regression test: 503 host-stalled on a settings read triggers f.suspect().
func TestSettingsForStalled503SuspectsHost(t *testing.T) {
	old := stallProbeEvery
	stallProbeEvery = 30 * time.Millisecond
	t.Cleanup(func() { stallProbeEvery = old })

	const idDesk = "DESK-2222-DESK-2222"
	desk := newStuckHost(t, "desk", idDesk)
	fs := startFront(t, Options{}, HostConfig{Name: "desk", URL: LocalURL, Dial: desk.ln.Dial})
	online(t, fs.URL, 1)

	desk.stuck.Store(true)
	code, _, _ := probeGet(t, fs.URL+"/api/h/"+idDesk+"/providers")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("stalled providers read: got %d, want 503", code)
	}
	eventually(t, "desk marked offline after stalled settings read", func() bool {
		return !frontHosts(t, fs.URL)["desk"].Online
	})
	fs.stop()
}

// Regression test: readLine rejects lines exceeding its limit without unbounded allocation.
func TestReadLineBoundsOversizedStreamLine(t *testing.T) {
	t.Parallel()
	rd := bufio.NewReader(strings.NewReader("event: hello\n" + strings.Repeat("x", 200) + "\n"))
	line, err := readLine(rd, 64)
	if err != nil || string(line) != "event: hello\n" {
		t.Fatalf("first line: %q %v", line, err)
	}
	if _, err := readLine(rd, 64); err == nil {
		t.Fatal("expected error for oversized line")
	}
}

// Regression test: sendFocus delivers focus calls sequentially per device.
func TestSendFocusSerializedPerDevice(t *testing.T) {
	t.Parallel()
	var active atomic.Int32
	var overlap atomic.Bool
	var mu sync.Mutex
	var got []string

	ln := pipe.New()
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			w.Write([]byte("event: hello\ndata: {}\n\n"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		if r.URL.Path == "/api/state" {
			api.WriteJSON(w, 200, map[string]any{"host": "host-a", "hostId": "HOST-F1"})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/focus") {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			time.Sleep(10 * time.Millisecond)
			mu.Lock()
			got = append(got, r.URL.Path)
			mu.Unlock()
			active.Add(-1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(404)
	})}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })

	f := New(Options{MinBackoff: 20 * time.Millisecond}, []HostConfig{{Name: "host-a", URL: LocalURL, Dial: ln.Dial}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })

	eventually(t, "host-a online", func() bool {
		l := f.all()[0]
		f.mu.Lock()
		defer f.mu.Unlock()
		return l.online
	})
	l := f.all()[0]
	for i := 0; i < 6; i++ {
		f.sendFocus("dev-1", []focusCall{{l: l, id: fmt.Sprintf("t_%d", i)}})
	}
	eventually(t, "all 6 focus calls delivered", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 6
	})
	if overlap.Load() {
		t.Fatal("focus calls for the same device overlapped concurrently")
	}
	mu.Lock()
	defer mu.Unlock()
	for i := 0; i < 6; i++ {
		want := fmt.Sprintf("/api/threads/t_%d/focus", i)
		if got[i] != want {
			t.Fatalf("focus order[%d] = %s, want %s (all: %v)", i, got[i], want, got)
		}
	}
}
