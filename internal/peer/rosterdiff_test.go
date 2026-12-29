package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/roster"
)

// linkedEnv is an install with a mesh and a count of what its peer port was asked.
type linkedEnv struct {
	*Env
	addr string
	old  bool        // it knows no /roster/diff
	deaf atomic.Bool // it takes no statement it is sent

	mu    sync.Mutex
	asks  []string
	bytes int
}

func (l *linkedEnv) take() (asks []string, n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	asks, n = l.asks, l.bytes
	l.asks, l.bytes = nil, 0
	return
}

type countWriter struct {
	http.ResponseWriter
	l *linkedEnv
}

func (c countWriter) Write(b []byte) (int, error) {
	c.l.mu.Lock()
	c.l.bytes += len(b)
	c.l.mu.Unlock()
	return c.ResponseWriter.Write(b)
}

func (c countWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func newLinkedEnv(t *testing.T, name string, old bool) *linkedEnv {
	t.Helper()
	dir := t.TempDir()
	key, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ros, err := roster.Open(dir, key, name, nil)
	if err != nil {
		t.Fatal(err)
	}
	l := &linkedEnv{Env: &Env{Key: key, Roster: ros, Name: name, Drive: OpenDrive(dir), Logf: t.Logf}, old: old}
	inner := l.Handler(http.NotFoundHandler())
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.old && r.URL.Path == rosterDiffPath {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		l.mu.Lock()
		l.asks, l.bytes = append(l.asks, r.URL.Path), l.bytes+len(body)
		l.mu.Unlock()
		if l.deaf.Load() {
			var ask rosterAsk
			json.Unmarshal(body, &ask)
			ask.Add = nil
			body, _ = json.Marshal(ask)
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		inner.ServeHTTP(countWriter{w, l}, r)
	})
	l.Mesh = peerlink.New(peerlink.Config{Key: key, Dialer: &peerlink.Dialer{Key: key}, Handler: h, MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond,
		Members: func() (out []peerlink.Peer) {
			for _, m := range ros.Members() {
				if m.ID != key.ID() {
					out = append(out, peerlink.Peer{ID: m.ID, Key: m.Key, Name: m.Name, Host: m.Host, Port: m.Port})
				}
			}
			return
		},
		Member: func(pub ed25519.PublicKey, chain []roster.Statement) (peerlink.Peer, bool) {
			m, ok := l.MemberByKey(pub, chain)
			return peerlink.Peer{ID: m.ID, Key: m.Key, Name: m.Name}, ok
		}})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := peerlink.ServeMesh(ln, key, h, l.Mesh.Accept)
	if err != nil {
		t.Fatal(err)
	}
	l.addr = ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	go l.Mesh.Run(ctx)
	t.Cleanup(func() { cancel(); srv.Close() })
	return l
}

// two are paired installs with a link; a syncs.
func two(t *testing.T, old bool) (a, b *linkedEnv) {
	t.Helper()
	a, b = newLinkedEnv(t, "host-a", false), newLinkedEnv(t, "host-b", old)
	b.Roster.Add(a.Key.Public, "host-a", "", 0)
	host, port, _ := net.SplitHostPort(b.addr)
	n, _ := strconv.Atoi(port)
	a.Roster.Add(b.Key.Public, "host-b", host, n)
	a.Mesh.Changed()
	for end := time.Now().Add(10 * time.Second); !a.Mesh.Up(b.Key.ID()); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no link")
		}
	}
	return
}

func same(t *testing.T, a, b *linkedEnv) {
	t.Helper()
	_, x := a.Roster.Held()
	_, y := b.Roster.Held()
	if x != y {
		t.Fatalf("the rosters differ: %d and %d statements", len(a.Roster.Statements()), len(b.Roster.Statements()))
	}
}

func TestRostersExchangeOnlyWhatDiffers(t *testing.T) {
	t.Parallel()
	a, b := two(t, false)
	for i := range 30 {
		a.Roster.DeviceAdd(fmt.Sprintf("device-%d", i), "phone", "code")
	}
	b.Roster.DeviceAdd("device-b", "tablet", "code")
	ctx := context.Background()
	a.Sync(ctx)
	same(t, a, b)
	if asks, _ := b.take(); len(asks) != 3 {
		t.Errorf("the first exchange: %v, want 3 steps", asks)
	}

	a.Sync(ctx)
	if asks, n := b.take(); len(asks) != 1 || n > 500 {
		t.Errorf("nothing differs: %v and %d bytes, want one small request", asks, n)
	}

	// What this side adds is there after one request: a revoke waits for nothing.
	a.Roster.DeviceRevoke("device-7")
	a.Sync(ctx)
	if !b.Roster.DeviceRevoked("device-7") {
		t.Error("the revoke did not arrive")
	}
	if asks, n := b.take(); len(asks) != 1 || n > 2000 {
		t.Errorf("one new statement: %v and %d bytes, want one small request", asks, n)
	}

	// What the other side adds comes with the next round, and only that.
	b.Roster.DeviceRevoke("device-8")
	a.Sync(ctx)
	if !a.Roster.DeviceRevoked("device-8") {
		t.Error("the peer's revoke did not arrive")
	}
	if asks, _ := b.take(); len(asks) != 2 {
		t.Errorf("the peer had one more: %v, want 2 steps", asks)
	}
	same(t, a, b)
}

// A statement one side keeps out is not offered again each round.
func TestADifferenceThatStaysIsSentOnce(t *testing.T) {
	t.Parallel()
	a, b := two(t, false)
	ctx := context.Background()
	a.Sync(ctx)
	b.deaf.Store(true)
	a.Roster.DeviceAdd("device-a", "phone", "code")
	a.Sync(ctx)
	b.take()
	a.Sync(ctx)
	if asks, n := b.take(); len(asks) != 1 || n > 500 {
		t.Errorf("the difference that stayed: %v and %d bytes, want one small request", asks, n)
	}
	// Anything new on either side starts over.
	b.deaf.Store(false)
	b.Roster.DeviceAdd("device-b", "tablet", "code")
	a.Sync(ctx)
	same(t, a, b)
}

func TestAnOlderPeerGetsTheWholeRoster(t *testing.T) {
	t.Parallel()
	a, b := two(t, true)
	a.Roster.DeviceAdd("device-a", "phone", "code")
	b.Roster.DeviceAdd("device-b", "tablet", "code")
	a.Sync(context.Background())
	same(t, a, b)
	if asks, _ := b.take(); strings.Join(asks, " ") != "/roster" {
		t.Errorf("asks: %v", asks)
	}
}

func TestAStrangerGetsNoRosterDiff(t *testing.T) {
	t.Parallel()
	a := newLinkedEnv(t, "host-a", false)
	stranger, _ := identity.Load(t.TempDir())
	conn, err := (&peerlink.Dialer{Key: stranger}).DialTLS(context.Background(), a.Key.ID(), a.addr)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: peerlink.Once(conn)}).Post("https://peer"+rosterDiffPath, "application/json", strings.NewReader(`{"sum":"x","have":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("a stranger: %d, want 403", resp.StatusCode)
	}
}
