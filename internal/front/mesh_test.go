package front

import (
	"context"
	"crypto/ed25519"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/roster"
)

// testInstall is an install on the peer link (fyr-peer/2): its peer port, served
// by h, and its mesh to the members it is given.
type testInstall struct {
	key  *identity.Key
	addr string
	mesh *peerlink.Mesh

	mu      sync.Mutex
	members map[string]peerlink.Peer
}

func newTestInstall(t *testing.T, key *identity.Key, h http.Handler) *testInstall {
	t.Helper()
	in := &testInstall{key: key, members: map[string]peerlink.Peer{}}
	if h == nil {
		h = http.NotFoundHandler()
	}
	in.mesh = peerlink.New(peerlink.Config{Key: key, Dialer: &peerlink.Dialer{Key: key}, Handler: h,
		MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond, DialTimeout: time.Second,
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
	ln, err := net.Listen("tcp", "127.0.0.1:0")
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
	t.Cleanup(func() { cancel(); srv.Close() })
	return in
}

// know makes other a member; dial: this side dials it at its address.
func (in *testInstall) know(other *testInstall, dial bool) {
	in.knowID(other.key, other.addr, dial)
}

func (in *testInstall) knowID(k *identity.Key, addr string, dial bool) {
	p := peerlink.Peer{ID: k.ID(), Key: k.Public, Name: k.ID()}
	if dial {
		h, port, _ := net.SplitHostPort(addr)
		p.Host = h
		p.Port, _ = strconv.Atoi(port)
	}
	in.mu.Lock()
	in.members[p.ID] = p
	in.mu.Unlock()
	in.mesh.Changed()
}

// linked makes front and host members of each other (the front dials) and waits
// for the link.
func linked(t *testing.T, front, host *testInstall) {
	t.Helper()
	host.know(front, false)
	front.know(host, true)
	eventually(t, "the link to "+host.key.ID(), func() bool { return front.mesh.Up(host.key.ID()) })
}

// toURL proxies a peer port to a test host at u, with u's Host: a request over the
// link names the link, not the loopback address the host serves.
func toURL(u *url.URL) http.Handler {
	return &httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) { pr.SetURL(u) }}
}
