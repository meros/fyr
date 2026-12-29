package front

// V0.front-delta-sync: how long a change on another host takes to reach a phone
// that is connected to this front. Two installs over a real peer link, a phone
// that syncs as the web client does (web/src/state/sync.ts), and a network with
// delay and limited bandwidth between each pair. It runs for about a minute, so
// only when asked:
//
//	FYR_SYNCBENCH=1 go test ./internal/front -run TestSyncBench -v

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/roster"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/store"
)

// wire is a TCP proxy with a one-way delay and a bandwidth, the same each way.
// Down, it resets what is open and refuses what comes.
type wire struct {
	ln    net.Listener
	to    atomic.Pointer[string]
	delay time.Duration
	rate  float64 // bytes a second
	bytes atomic.Int64

	mu    sync.Mutex
	down  bool
	conns map[net.Conn]struct{}
}

func newWire(t *testing.T, to string, rtt time.Duration, mbit float64) *wire {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{ln: ln, delay: rtt / 2, rate: mbit * 1e6 / 8, conns: map[net.Conn]struct{}{}}
	w.to.Store(&to)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go w.serve(c)
		}
	}()
	t.Cleanup(func() { ln.Close(); w.set(true) })
	return w
}

func (w *wire) addr() string { return w.ln.Addr().String() }

func (w *wire) set(down bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.down = down
	if down {
		for c := range w.conns {
			c.(*net.TCPConn).SetLinger(0)
			c.Close()
		}
		clear(w.conns)
	}
}

func (w *wire) keep(c net.Conn) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.down {
		c.Close()
		return false
	}
	w.conns[c] = struct{}{}
	return true
}

func (w *wire) serve(a net.Conn) {
	if !w.keep(a) {
		return
	}
	time.Sleep(2 * w.delay) // the handshake's round trip
	b, err := net.Dial("tcp", *w.to.Load())
	if err != nil {
		a.Close()
		return
	}
	if !w.keep(b) {
		a.Close()
		return
	}
	go w.pipe(a, b)
	w.pipe(b, a)
}

func (w *wire) pipe(from, to net.Conn) {
	type chunk struct {
		b  []byte
		at time.Time
	}
	q := make(chan chunk, 1024)
	go func() {
		defer to.Close()
		for c := range q {
			time.Sleep(time.Until(c.at))
			if _, err := to.Write(c.b); err != nil {
				from.Close()
				for range q {
				}
				return
			}
		}
	}()
	defer close(q)
	free := time.Now()
	for {
		b := make([]byte, 4096)
		n, err := from.Read(b)
		if n > 0 {
			w.bytes.Add(int64(n))
			if now := time.Now(); free.Before(now) {
				free = now
			}
			free = free.Add(time.Duration(float64(n) / w.rate * float64(time.Second)))
			q <- chunk{b[:n], free.Add(w.delay)}
			time.Sleep(time.Until(free))
		}
		if err != nil {
			return
		}
	}
}

// benchHost is an install that can stop and start again on the same store, key
// and port, as an update does.
type benchHost struct {
	t    *testing.T
	db   string
	key  *identity.Key
	port string

	st   *store.Store
	eng  *engine.Engine
	in   *testInstall
	stop func()
}

func (h *benchHost) start(front *identity.Key) {
	st, err := store.Open(h.db)
	if err != nil {
		h.t.Fatal(err)
	}
	h.st, h.eng = st, engine.New(st)
	h.eng.ColdAfter = 24 * time.Hour
	if err := h.eng.Load(); err != nil {
		h.t.Fatal(err)
	}
	s := &server.Server{Engine: h.eng, BuildID: "bench", Host: "far", ID: h.key.ID()}
	handler := s.LinkHandler(benchGate{front.ID()})
	h.in = benchInstall(h.t, h.key, handler, h.port, &h.stop)
	h.port = h.in.addr
}

type benchGate struct{ id string }

func (g benchGate) Member(*http.Request) (string, bool)            { return g.id, true }
func (g benchGate) DeviceRevoked(string) bool                      { return false }
func (g benchGate) DeviceKnown(string) bool                        { return true }
func (g benchGate) ClientReadOnly(string) bool                     { return false }
func (g benchGate) MayDrive(string) bool                           { return true }
func (g benchGate) Track(string, context.CancelFunc) (done func()) { return func() {} }

// benchInstall is newTestInstall with the waits fyrd has, and a stop.
func benchInstall(t *testing.T, key *identity.Key, h http.Handler, addr string, stop *func()) *testInstall {
	in := &testInstall{key: key, members: map[string]peerlink.Peer{}}
	in.mesh = newBenchMesh(in, key, h)
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	var ln net.Listener
	var err error
	for range 100 {
		if ln, err = net.Listen("tcp", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	srv, err := peerlink.ServeMesh(ln, key, h, in.mesh.Accept)
	if err != nil {
		t.Fatal(err)
	}
	in.addr = ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	go in.mesh.Run(ctx)
	*stop = sync.OnceFunc(func() { cancel(); srv.Close() })
	t.Cleanup(*stop)
	return in
}

// phone syncs as the web client does: the stream first, then the front's state,
// then each host's index and the threads that differ, 40 at a time.
type phone struct {
	base string
	c    *http.Client

	mu      sync.Mutex
	have    map[string]map[string]any // host/thread
	hosts   map[string]bool           // online, by id
	loads   int                       // host loads not done yet
	cancel  context.CancelFunc
	fetched int
}

func (p *phone) get(ctx context.Context, path string) (map[string]any, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", p.base+path, nil)
	resp, err := p.c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", path, resp.Status)
	}
	return decode(b)
}

func (p *phone) open() {
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.cancel, p.loads = cancel, 1
	p.mu.Unlock()
	go func() {
		for ctx.Err() == nil {
			p.run(ctx)
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
}

func (p *phone) close() { p.cancel(); p.c.CloseIdleConnections() }

func (p *phone) run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", p.base+"/api/front/stream", nil)
	resp, err := p.c.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	rd := bufio.NewReaderSize(resp.Body, 1<<20)
	var ev string
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\n")
		if e, ok := strings.CutPrefix(line, "event: "); ok {
			ev = e
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		m, _ := decode([]byte(data))
		switch ev {
		case "hello":
			p.mu.Lock()
			p.loads = 1
			p.mu.Unlock()
			go p.load(ctx)
		case "thread":
			host, _ := m["host"].(string)
			p.take(host, m)
		case "thread.patch":
			host, _ := m["host"].(string)
			id, _ := m["id"].(string)
			patch, _ := m["patch"].(map[string]any)
			base, _ := m["base"].(json.Number)
			p.mu.Lock()
			old := p.have[host+"/"+id]
			p.mu.Unlock()
			if b, _ := base.Int64(); old != nil && revOf(old) == b {
				p.take(host, core.MergePatch(old, patch).(map[string]any))
			}
		case "hosts":
			hs, _ := m["hosts"].([]any)
			if p.reach(hs) {
				p.mu.Lock()
				p.loads++
				p.mu.Unlock()
				go p.load(ctx)
			}
		}
	}
}

func (p *phone) reach(hs []any) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := false
	for _, x := range hs {
		h := x.(map[string]any)
		id, _ := h["id"].(string)
		on := h["online"] == true
		if was, ok := p.hosts[id]; !ok || was != on {
			changed = true
		}
		p.hosts[id] = on
	}
	return changed
}

func (p *phone) take(host string, m map[string]any) {
	id, _ := m["id"].(string)
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.have[host+"/"+id]; old == nil || revOf(m) >= revOf(old) {
		p.have[host+"/"+id] = m
	}
}

func (p *phone) load(ctx context.Context) {
	defer func() { p.mu.Lock(); p.loads--; p.mu.Unlock() }()
	fr, err := p.get(ctx, "/api/front/state")
	if err != nil {
		return
	}
	hs, _ := fr["hosts"].([]any)
	p.reach(hs)
	var wg sync.WaitGroup
	for _, x := range hs {
		id, _ := x.(map[string]any)["id"].(string)
		if id == "" {
			continue
		}
		wg.Go(func() {
			st, err := p.get(ctx, "/api/h/"+id+"/state?index=1")
			if err != nil {
				return
			}
			var want []string
			idx, _ := st["index"].([]any)
			p.mu.Lock()
			for _, x := range idx {
				e := x.(map[string]any)
				tid, _ := e["id"].(string)
				if old := p.have[id+"/"+tid]; old == nil || revOf(old) != revOf(e) {
					want = append(want, tid)
				}
			}
			p.fetched += len(want)
			p.mu.Unlock()
			for ids := range slices.Chunk(want, 40) {
				time.Sleep(30 * time.Millisecond)
				b, err := p.get(ctx, "/api/h/"+id+"/state?only=threads&ids="+strings.Join(ids, ","))
				if err != nil {
					return
				}
				ts, _ := b["threads"].([]any)
				for _, x := range ts {
					p.take(id, x.(map[string]any))
				}
			}
		})
	}
	wg.Wait()
}

// current: the phone holds title for the thread and no load is running.
func (p *phone) current(host, id, title string, whole bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.have[host+"/"+id]
	return t != nil && t["title"] == title && (!whole || p.loads == 0)
}

func TestSyncBench(t *testing.T) {
	if os.Getenv("FYR_SYNCBENCH") == "" {
		t.Skip("set FYR_SYNCBENCH=1 (about a minute)")
	}
	num := func(k string, def float64) float64 {
		if v, err := strconv.ParseFloat(os.Getenv(k), 64); err == nil {
			return v
		}
		return def
	}
	threads := int(num("FYR_SYNCBENCH_THREADS", 2400))
	linkRTT := time.Duration(num("FYR_SYNCBENCH_RTT", 300)) * time.Millisecond
	linkMbit := num("FYR_SYNCBENCH_MBIT", 3)

	hk, fk := mustKey(t), mustKey(t)
	far := &benchHost{t: t, db: filepath.Join(t.TempDir(), "db"), key: hk}
	seedBench(t, far.db, threads)
	far.start(fk)

	lnk := newWire(t, far.port, linkRTT, linkMbit)
	var stopFront func()
	fin := benchInstall(t, fk, http.NotFoundHandler(), "", &stopFront)
	f := New(Options{Name: "front", ID: fk.ID(), BuildID: "bench", Web: fstest.MapFS{"index.html": {Data: []byte("x")}}, Logf: t.Logf}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.Run(ctx)
	fs := httptest.NewServer(f.Handler())
	defer fs.Close()
	defer fs.CloseClientConnections()
	far.in.know(fin, false)
	fin.knowID(hk, lnk.addr(), true)
	f.UsePeerLink(hk.ID(), "far", PeerEndpoint{ID: hk.ID(), Addr: lnk.addr(), Mesh: fin.mesh})

	fu, _ := url.Parse(fs.URL)
	cell := newWire(t, fu.Host, 60*time.Millisecond, 20)
	p := &phone{base: "http://" + cell.addr(), c: &http.Client{}, have: map[string]map[string]any{}, hosts: map[string]bool{}}

	wait := func(what string, limit time.Duration, ok func() bool) time.Duration {
		at := time.Now()
		for !ok() {
			if time.Since(at) > limit {
				t.Logf("%-46s not within %v", what, limit)
				return -1
			}
			time.Sleep(2 * time.Millisecond)
		}
		return time.Since(at)
	}
	report := func(what string, d time.Duration, linkBytes, cellBytes int64) {
		t.Logf("RESULT %-44s %8.0f ms  link %6d kB  phone %6d kB", what, float64(d.Microseconds())/1000, linkBytes/1000, cellBytes/1000)
	}
	ids := func() []string {
		var out []string
		for _, e := range far.eng.Index() {
			out = append(out, e.ID)
		}
		slices.Sort(out)
		return out
	}()
	n := 0
	rename := func(id string) string {
		n++
		title := fmt.Sprintf("title %d", n)
		if r := far.eng.Command(api.Cmd{CommandID: fmt.Sprintf("bench%d-%d", time.Now().UnixNano(), n), Action: "thread.rename", ThreadID: id, Args: core.Args{"title": title}}); !r.OK {
			t.Fatalf("rename: %+v", r)
		}
		return title
	}
	host := hk.ID()
	measure := func(what string, limit time.Duration, act func() (id, title string), from func(), whole bool) time.Duration {
		id, title := act()
		l0, c0 := lnk.bytes.Load(), cell.bytes.Load()
		from()
		d := wait(what, limit, func() bool { return p.current(host, id, title, whole) })
		report(what, d, lnk.bytes.Load()-l0, cell.bytes.Load()-c0)
		return d
	}
	none := func() {}

	p.open()
	measure("first sync, nothing stored", 100*time.Second, func() (string, string) { return ids[0], rename(ids[0]) }, none, true)

	// (a) a live change
	var live []time.Duration
	for i := range 9 {
		title := ""
		at := time.Now()
		title = rename(ids[10+i])
		wait("live", 20*time.Second, func() bool { return p.current(host, ids[10+i], title, false) })
		live = append(live, time.Since(at))
		time.Sleep(200 * time.Millisecond)
	}
	slices.Sort(live)
	report("(a) a live change, median of 9", live[4], 0, 0)

	// (b) the app comes back
	measure("(b) the app comes back, 30 threads changed", 60*time.Second, func() (string, string) {
		p.close()
		time.Sleep(300 * time.Millisecond)
		title := ""
		for i := range 30 {
			title = rename(ids[100+i])
		}
		time.Sleep(3 * time.Second) // the front takes them
		return ids[129], title
	}, p.open, true)

	// (c) the link drops: at once back, and gone for 10 s
	measure("(c1) the link is cut and works at once", 20*time.Second, func() (string, string) {
		lnk.set(true)
		title := rename(ids[200])
		return ids[200], title
	}, func() { lnk.set(false) }, true)
	time.Sleep(time.Second)
	measure("(c2) the link is away for 10 s", 60*time.Second, func() (string, string) {
		lnk.set(true)
		title := rename(ids[201])
		time.Sleep(10 * time.Second)
		return ids[201], title
	}, func() { lnk.set(false) }, true)
	time.Sleep(time.Second)

	// (d) the far host restarts for an update
	p.mu.Lock()
	p.fetched = 0
	p.mu.Unlock()
	measure("(d) the far host restarts", 100*time.Second, func() (string, string) {
		far.stop()
		far.eng.Close()
		far.st.Close()
		far.start(fk)
		far.in.know(fin, false)
		return ids[202], rename(ids[202])
	}, none, true)
	// The phone holds what the host has: nothing was lost on the way.
	time.Sleep(2 * time.Second)
	missing := 0
	p.mu.Lock()
	for _, e := range far.eng.Index() {
		if x := p.have[host+"/"+e.ID]; x == nil || revOf(x) != e.Rev {
			missing++
		}
	}
	t.Logf("RESULT after the restart the phone fetched %d threads; %d of %d are not at the host's rev", p.fetched, missing, len(ids))
	p.mu.Unlock()
	p.close()
}

// seedBench stores n threads of about the size real ones have (7 kB of JSON,
// 2 kB compressed), nearly all settled two days ago.
func seedBench(t *testing.T, db string, n int) {
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := engine.New(st)
	defer e.Close()
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-48 * time.Hour)
	e.SetNow(func() time.Time { now = now.Add(time.Millisecond); return now })
	r := rand.New(rand.NewSource(1))
	words := make([]string, 200)
	for i := range words {
		b := make([]byte, 3+r.Intn(8))
		for j := range b {
			b[j] = byte('a' + r.Intn(26))
		}
		words[i] = string(b)
	}
	text := func(size int) string {
		var b strings.Builder
		for b.Len() < size {
			b.WriteString(words[r.Intn(len(words))] + " ")
		}
		return b.String()
	}
	cwd := t.TempDir()
	for i := range n {
		c := e.Command(api.Cmd{CommandID: fmt.Sprintf("c%d", i), Action: "thread.create", Args: core.Args{"cwd": cwd, "text": text(200)}})
		if !c.OK {
			t.Fatalf("create: %+v", c)
		}
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindDigest, Thread: c.ThreadID, Args: core.DigestArgs{Summary: text(5200)}}); err != nil {
			t.Fatal(err)
		}
		if i%50 != 0 {
			if s := e.Command(api.Cmd{CommandID: fmt.Sprintf("s%d", i), Action: "thread.settle", ThreadID: c.ThreadID}); !s.OK {
				t.Fatalf("settle: %+v", s)
			}
		}
	}
	b, _ := json.Marshal(e.Snapshot())
	t.Logf("seeded %d threads, %d kB of JSON", n, len(b)/1000)
}

// newBenchMesh is a mesh with the waits fyrd has.
func newBenchMesh(in *testInstall, key *identity.Key, h http.Handler) *peerlink.Mesh {
	return peerlink.New(peerlink.Config{Key: key, Dialer: &peerlink.Dialer{Key: key}, Handler: h,
		Members: func() []peerlink.Peer {
			in.mu.Lock()
			defer in.mu.Unlock()
			var out []peerlink.Peer
			for _, p := range in.members {
				out = append(out, p)
			}
			return out
		},
		Member: func(k ed25519.PublicKey, _ []roster.Statement) (peerlink.Peer, bool) {
			in.mu.Lock()
			defer in.mu.Unlock()
			p, ok := in.members[identity.IDOf(k)]
			return p, ok
		},
	})
}
