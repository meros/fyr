package front

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/meros/fyr/internal/peerlink"
)

func oldReq(addr, actor string) *http.Request {
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.RemoteAddr = addr
	if actor != "" {
		r.Header.Set("Fyr-Actor", actor)
	}
	return r
}

// V0.app-session-at-start: a use of the old listener counts for a day, under
// the install that says it sent it, else the address; the list is bounded.
func TestOldUsesNamesWhoUsedTheOldLink(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	u := &OldUses{Now: func() time.Time { return now }}
	u.Hear(oldReq("100.64.0.9:5000", "v=1; kind=install; id=AAAA-BBBB-CCCC-DDDD; how=link"))
	now = now.Add(time.Minute)
	u.Hear(oldReq("100.64.0.9:5001", "v=1; kind=device; id=dev_1; how=local; front=AAAA-BBBB-CCCC-DDDD"))
	u.Hear(oldReq("100.64.0.8:5000", "")) // an older front names nobody
	f := &Front{opt: Options{OldUses: u}}
	f.links.Store(&[]*link{})
	o := f.oldLink(t.Context())
	if o == nil || len(o.Fronts) != 2 || len(o.Hosts) != 0 {
		t.Fatalf("%+v (want the install once, and the address)", o)
	}
	for _, x := range o.Fronts {
		if x.Paired || !x.At.Equal(now) || (x.Name != "100.64.0.9" && x.Name != "100.64.0.8") {
			t.Errorf("%+v", x)
		}
	}
	now = now.Add(oldUseFor)
	if o := f.oldLink(t.Context()); o != nil {
		t.Fatalf("a day later: %+v", o)
	}
	for i := 0; i < 3*maxOldUses; i++ {
		u.Hear(oldReq("100.64.1."+string(rune('0'+i%10))+string(rune('0'+i/10))+":1", ""))
	}
	if n := len(u.by); n > maxOldUses {
		t.Fatalf("keeps %d", n)
	}
	(*OldUses)(nil).Hear(oldReq("100.64.0.9:1", "")) // an install with no front
}

// A configured host is named until it has a pinned link; with one that is down
// it is named only while it answers, which is then over the old link.
func TestOldLinkHostsAreTheOnesWithoutAPinnedLink(t *testing.T) {
	t.Parallel()
	f := New(Options{Name: "front"}, []HostConfig{{Name: "host-a", URL: "http://100.64.0.7:7778", Remote: true}})
	if o := f.oldLink(t.Context()); o == nil || len(o.Hosts) != 1 || o.Hosts[0] != (OldLinkHost{Name: "host-a"}) {
		t.Fatalf("%+v", o)
	}
	l := f.all()[0]
	l.lt.attach(PeerEndpoint{ID: "AAAA", Addr: "host-a:7779", Mesh: peerlink.New(peerlink.Config{Key: mustKey(t)})})
	if o := f.oldLink(t.Context()); o != nil {
		t.Fatalf("a host that is off: %+v", o)
	}
	l.online = true
	if o := f.oldLink(t.Context()); o == nil || len(o.Hosts) != 1 || !o.Hosts[0].Paired {
		t.Fatalf("a host that answers while its link is down: %+v", o)
	}
}
