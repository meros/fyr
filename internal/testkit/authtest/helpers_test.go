package authtest_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/testkit/authtest"
)

func withIP(n authtest.Node, ip string) authtest.Node { n.IP = ip; return n }

// newLoopbackServer serves h on a loopback port and returns its URL.
func newLoopbackServer(t *testing.T, h http.Handler) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

// pairPort is an HTTP client to the install want on its peer port's fyr-peer/1
// side, the one pairing uses: each request on a new connection whose handshake
// pinned want.
func pairPort(d *peerlink.Dialer, want, addr string) *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialTLSContext:    func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialTLS(ctx, want, addr) },
		DisableKeepAlives: true,
	}}
}
