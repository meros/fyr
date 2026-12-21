package front

// SPEC V0.158: a front reaches a host over its peer link; V0.observe-gone:
// when the link cannot be made, nothing else is tried.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/meros/fyr/internal/identity"
)

func TestLinkTransportPrefersThePeerLinkAndFallsBack(t *testing.T) {
	t.Parallel()
	var viaPeer, viaWhois int
	host := newTestInstall(t, mustKey(t), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { viaPeer++; w.Write([]byte("peer")) }))
	front := newTestInstall(t, mustKey(t), nil)
	whois := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { viaWhois++; w.Write([]byte("whois")) }))
	t.Cleanup(whois.Close)
	wu, _ := url.Parse(whois.URL)

	lt := &linkTransport{direct: http.DefaultTransport, directBase: wu}
	get := func() (string, error) {
		req, _ := http.NewRequest("GET", whois.URL+"/x", nil)
		resp, err := lt.RoundTrip(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b := make([]byte, 16)
		n, _ := resp.Body.Read(b)
		return string(b[:n]), nil
	}
	if got, err := get(); err != nil || got != "whois" { // no peer link: its own URL (in fyrd, the pipe)
		t.Fatalf("before a peer link: %q %v", got, err)
	}
	linked(t, front, host)
	lt.attach(PeerEndpoint{ID: host.key.ID(), Addr: host.addr, Mesh: front.mesh})
	if got, err := get(); err != nil || got != "peer" {
		t.Fatalf("with a peer link: %q %v", got, err)
	}
	// V0.observe-gone: the peer link cannot be made (a wrong id pinned): the
	// request fails; the old link is not a fallback.
	wrong := mustKey(t)
	front.knowID(wrong, host.addr, true)
	lt.attach(PeerEndpoint{ID: wrong.ID(), Addr: host.addr, Mesh: front.mesh})
	if got, err := get(); err == nil {
		t.Fatalf("with the peer link down: %q", got)
	}
	if viaPeer != 1 || viaWhois != 1 {
		t.Errorf("peer %d whois %d", viaPeer, viaWhois)
	}
}

func mustKey(t *testing.T) *identity.Key {
	k, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// V0.160: a host removed from the roster is dropped (V0.observe-gone: also one
// that was configured by its address).
func TestDropPeers(t *testing.T) {
	t.Parallel()
	host := newTestInstall(t, mustKey(t), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{}")) }))
	front := newTestInstall(t, mustKey(t), nil)
	hostKey, addr := host.key, host.addr
	whois := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{}")) }))
	t.Cleanup(whois.Close)
	f := New(Options{Name: "front", MinBackoff: 20 * time.Millisecond}, []HostConfig{{Name: "old", URL: whois.URL, Remote: true}})
	f.UsePeerLink(hostKey.ID(), "old", PeerEndpoint{ID: hostKey.ID(), Addr: addr, Mesh: front.mesh})
	// a peer-only host
	other := mustKey(t)
	f.UsePeerLink(other.ID(), "peeronly", PeerEndpoint{ID: other.ID(), Addr: "127.0.0.1:1", Mesh: front.mesh})
	if n := len(f.all()); n != 2 {
		t.Fatalf("%d hosts", n)
	}
	// both are removed from the roster: both go, also the one configured by its address
	f.DropPeers(func(string) bool { return false })
	if n := len(f.all()); n != 0 {
		t.Fatalf("after the removal: %d hosts", n)
	}
	// a rotated key: the same host on a new id replaces the endpoint and keeps the pin
	k2 := mustKey(t)
	f.UsePeerLink(hostKey.ID(), "old", PeerEndpoint{ID: hostKey.ID(), Addr: addr, Mesh: front.mesh})
	f.pins["old"] = hostKey.ID()
	f.UsePeerLink(k2.ID(), "old", PeerEndpoint{ID: k2.ID(), Addr: addr, Mesh: front.mesh})
	if f.all()[0].lt.peerID() != k2.ID() {
		t.Errorf("the peer link is pinned to %s after the rotation", f.all()[0].lt.peerID())
	}
	if f.pins["old"] != k2.ID() {
		t.Errorf("the pinned host id is %s, not the rotated key's", f.pins["old"])
	}
}
