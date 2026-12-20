package session

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func phone(t *testing.T, s *Store, c *clock, agent string) (string, *Device) {
	t.Helper()
	sess, d, res := s.EnrolTailnet("nPHONE", "phone.ts.net", agent, false)
	if res != EnrolSession {
		t.Fatalf("enrol: %v", res)
	}
	c.t = c.t.Add(time.Second) // a session used at the instant it was made reads as unused
	if _, ok := s.Lookup(sess); !ok {
		t.Fatal("lookup")
	}
	return sess, d
}

// V0.one-client-per-device (2): one node enrolled twice with use in between is
// one client, and signing out either session ends both.
func TestSigningOutANodeEndsAllItsSessions(t *testing.T) {
	for _, by := range []string{"a session's id", "the client's id"} {
		s, _, c := newTest(t)
		one, d := phone(t, s, c, "Chrome on Android")
		c.t = c.t.Add(2 * time.Minute)
		two, d2 := phone(t, s, c, "Chrome on Android")
		if one == two {
			t.Fatal("the fixture needs two sessions")
		}
		_, local := s.Mint(HowLocal, "laptop")
		l := s.List()
		if len(l) != 2 {
			t.Fatalf("%d entries, want the phone and the laptop: %+v", len(l), l)
		}
		for _, v := range l {
			if v.Node != "" && (v.ID != "node:nPHONE" || v.Name != "phone" || v.Agent != "Chrome on Android" || v.Count != 2 || len(v.Sessions) != 2) {
				t.Fatalf("the phone: %+v", v)
			}
		}
		id := d.ID
		if by == "the client's id" {
			id = d.Client()
		}
		var gone Gone
		s.OnRevoke(func(g Gone) { gone = g })
		if ids := s.Revoke(id, "owner.sock"); len(ids) != 1 || ids[0] != "node:nPHONE" {
			t.Fatalf("%s: signed out %v", by, ids)
		}
		for _, x := range []string{one, two} {
			if _, ok := s.Lookup(x); ok {
				t.Errorf("%s: a session of the phone still works", by)
			}
		}
		if len(gone.Sessions) != 2 || !strings.Contains(strings.Join(gone.Sessions, " "), d2.ID) {
			t.Errorf("%s: told of %+v", by, gone)
		}
		if !s.Has(local.ID) {
			t.Errorf("%s: the laptop was signed out too", by)
		}
		if b := s.Blocked(); len(b) != 1 || b[0].ID != "node:nPHONE" || b[0].Name != "phone" {
			t.Errorf("%s: blocked %+v", by, b)
		}
	}
}

// (5): a signed-out client can be allowed again, and then signs in by itself.
func TestAllowASignedOutClientAgain(t *testing.T) {
	s, _, c := newTest(t)
	old, d := phone(t, s, c, "Chrome on Android")
	s.Mint(HowLocal, "laptop") // the install is not empty: a new node would wait
	if _, ok := s.Allow(d.Client(), "owner.sock"); ok {
		t.Error("allowed a client that is not blocked")
	}
	s.Revoke(d.Client(), "owner.sock")
	if _, _, res := s.EnrolTailnet("nPHONE", "phone.ts.net", "Chrome", true); res != EnrolRefused {
		t.Fatalf("after the sign-out: %v", res)
	}
	var told ClientRef
	s.OnAllow(func(c ClientRef) { told = c })
	if c, ok := s.Allow(d.Client(), "owner.sock"); !ok || c.Name != "phone" || told.ID != d.Client() {
		t.Fatalf("allow: %+v %v, told %+v", c, ok, told)
	}
	if _, _, res := s.EnrolTailnet("nPHONE", "phone.ts.net", "Chrome", true); res != EnrolSession {
		t.Errorf("after the allow: %v", res)
	}
	if _, ok := s.Lookup(old); ok {
		t.Error("the old session came back")
	}
}

// (3): what another install said is taken once, in the order it was said; an
// allow gives a node back what it was here, and no more.
func TestApplyClient(t *testing.T) {
	s, kv, c := newTest(t)
	sess, d := phone(t, s, c, "Chrome on Android")
	s.Mint(HowLocal, "laptop")
	at := c.t
	s.ApplyClient(d.Client(), "phone", ClientBlocked, at.Add(time.Second))
	if _, ok := s.Lookup(sess); ok || s.NodeState("nPHONE") != "blocked" {
		t.Fatal("the other install's sign-out did not end the session here")
	}
	s.ApplyClient("node:nOTHER", "tablet", ClientBlocked, at.Add(time.Second)) // never seen here
	s.ApplyClient(d.Client(), "phone", ClientAllowed, at)                      // an older word, late
	if s.NodeState("nPHONE") != "blocked" {
		t.Fatal("an older allow undid a newer sign-out")
	}
	s.ApplyClient(d.Client(), "phone", ClientAllowed, at.Add(2*time.Second))
	s.ApplyClient("node:nOTHER", "tablet", ClientAllowed, at.Add(2*time.Second))
	if s.NodeState("nPHONE") != "approved" || s.NodeState("nOTHER") != "" {
		t.Fatalf("after the allow: phone %q, tablet %q", s.NodeState("nPHONE"), s.NodeState("nOTHER"))
	}
	// Signed out here: the roster's older allow, seen again or after a restart, changes nothing.
	s.Revoke(d.Client(), "owner.sock")
	s.ApplyClient(d.Client(), "phone", ClientAllowed, at.Add(2*time.Second))
	s2, err := Open(kv, c.now)
	if err != nil {
		t.Fatal(err)
	}
	s2.ApplyClient(d.Client(), "phone", ClientAllowed, at.Add(2*time.Second))
	if s2.NodeState("nPHONE") != "blocked" {
		t.Fatal("an allow that was applied before was applied again")
	}
}

// (6): the records of the build before are grouped where they are, and nobody
// is signed out: many sessions of one node, sessions with no node, and a node
// an older sign-out blocked while another of its sessions lived on.
func TestOldRecordsAreGroupedInPlace(t *testing.T) {
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	var recs []string
	rec := func(id, node string, days int) {
		n := ""
		if node != "" {
			n = `"node":"` + node + `",`
		}
		recs = append(recs, fmt.Sprintf(`{"id":%q,"name":"Chrome on Android","how":"tailnet",%s"created":%q,"lastSeen":%q,"hash":%q}`, id, n,
			now.AddDate(0, 0, -days-1).Format(time.RFC3339), now.AddDate(0, 0, -days).Format(time.RFC3339), hash("c-"+id)))
	}
	for i := 0; i < 30; i++ {
		rec(fmt.Sprintf("dev_p%d", i), "nPHONE", i)
	}
	rec("dev_old1", "", 30)
	rec("dev_old2", "", 31)
	rec("dev_dead", "nGONE", 100) // it had ended
	kv := &memKV{m: map[string]string{
		"auth.devices": "[" + strings.Join(recs, ",") + "]",
		"auth.nodes":   `{"nPHONE":{"state":"blocked","name":"Chrome on Android","device":"dev_p40","at":"2026-12-01T00:00:00Z"}}`,
	}}
	s, err := Open(kv, (&clock{t: now}).now)
	if err != nil {
		t.Fatal(err)
	}
	l := s.List()
	if len(l) != 2 || l[0].ID != "node:nPHONE" || l[0].Count != 30 || len(l[0].Sessions) != maxSessionViews || !l[0].Blocked || l[1].ID != UnboundClient || l[1].Count != 2 {
		t.Fatalf("the list: %+v", l)
	}
	if len(s.Blocked()) != 0 {
		t.Error("a client with live sessions is listed as signed out")
	}
	for i := 0; i < 30; i++ {
		if _, ok := s.Lookup(fmt.Sprintf("c-dev_p%d", i)); !ok {
			t.Fatalf("session %d was signed out by the update", i)
		}
	}
	// A session with no node goes under its node at its next use, also when an
	// older build blocked that node.
	if d, ok := s.BindNode("dev_old1", "nPHONE", "phone.ts.net", false); !ok || d.Client() != "node:nPHONE" {
		t.Fatalf("bind: %+v %v", d, ok)
	}
	// A sign-out from now on is the whole client's: a session bound later ends.
	s.Revoke("node:nPHONE", "owner.sock")
	if _, ok := s.BindNode("dev_old2", "nPHONE", "phone.ts.net", true); ok || s.Has("dev_old2") {
		t.Error("a session of a signed-out phone lived on")
	}
	if b := s.Blocked(); len(b) != 1 {
		t.Errorf("blocked: %+v", b)
	}
}

// A client on another install is listed and can be signed out here.
func TestRemoteClients(t *testing.T) {
	s, _, c := newTest(t)
	_, d := phone(t, s, c, "Chrome on Android")
	s.SetRemote(func() []Remote {
		return []Remote{{ClientRef: ClientRef{ID: d.Client(), Name: "phone", How: HowTailnet}, Hosts: []string{"host-b"}},
			{ClientRef: ClientRef{ID: "dev_far", Name: "Safari on iPad", How: HowLink}, Hosts: []string{"host-b"}}}
	})
	l := s.List()
	if len(l) != 2 || l[0].Count != 1 || len(l[0].Hosts) != 1 || l[1].ID != "dev_far" || l[1].Count != 0 {
		t.Fatalf("%+v", l)
	}
	var gone Gone
	s.OnRevoke(func(g Gone) { gone = g })
	if ids := s.Revoke("dev_far", "owner.sock"); len(ids) != 1 || len(gone.Clients) != 1 || gone.Clients[0].ID != "dev_far" {
		t.Errorf("signed out %v, told %+v", ids, gone)
	}
}
