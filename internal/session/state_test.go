package session

// SPEC V0.157, decision 0030 slice 2, on a fake clock.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Q4 and 3.4: the first node of an install with no device is let in at once;
// the second waits for approval; a blocked node gets nothing.
func TestEnrolTailnet(t *testing.T) {
	s, _, _ := newTest(t)
	sess, d, res := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome")
	if res != EnrolSession || sess == "" || d.Node != "nAAA" || s.NodeState("nAAA") != "approved" {
		t.Fatalf("the first node of an empty install: %v %+v", res, d)
	}
	if _, d2, res := s.EnrolTailnet("nBBB", "b.ts.net", "Safari"); res != EnrolPending || !d2.Pending || len(d2.Code) != 8 {
		t.Fatalf("the second node: %v %+v", res, d2)
	}
	if s.NodeState("nBBB") != "" {
		t.Error("a pending node was approved")
	}
	if _, _, res := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome"); res != EnrolSession {
		t.Error("an approved node is not let in silently")
	}
	s.Revoke(d.ID, "owner.sock")
	if _, _, res := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome"); res != EnrolRefused {
		t.Errorf("a revoked device's node enrolled again: %v", res)
	}
}

// Approval codes: used once, ended by five wrong tries, ended by time, and
// rate limited. A replayed code works no more.
func TestApprovalCodes(t *testing.T) {
	s, _, c := newTest(t)
	_, signed := s.Mint(HowLocal, "laptop")
	c.t = c.t.Add(time.Minute)
	_, pend, err := s.Pending(HowCode, "Safari on iPhone", "")
	if err != nil || len(pend.Code) != 8 || strings.ContainsAny(pend.Code, "01OI") {
		t.Fatalf("code %+v %v", pend, err)
	}
	d, err := s.ApproveCode(strings.ToLower(pend.Code[:4]+"-"+pend.Code[4:]), signed.ID)
	if err != nil || d.Pending || d.How != HowCode || d.By != signed.ID {
		t.Fatalf("approve: %+v %v", d, err)
	}
	if _, err := s.ApproveCode(pend.Code, signed.ID); err == nil {
		t.Error("a code worked twice")
	}

	// five wrong tries end every open code
	_, p2, _ := s.Pending(HowCode, "Firefox", "")
	for i := 0; i < 5; i++ {
		c.t = c.t.Add(10 * time.Second)
		if _, err := s.ApproveCode("WRONGONE", ""); err == nil {
			t.Fatal("a wrong code was accepted")
		}
	}
	if _, err := s.ApproveCode(p2.Code, ""); err == nil {
		t.Error("the sixth try with the right code worked after five wrong ones")
	}

	// time ends a code
	c.t = c.t.Add(time.Hour)
	_, p3, _ := s.Pending(HowCode, "Edge", "")
	c.t = c.t.Add(codeTTL + time.Second)
	if _, err := s.ApproveCode(p3.Code, ""); err == nil {
		t.Error("an expired code worked")
	}
	for _, d := range s.List() {
		if d.Pending {
			t.Errorf("an expired pending device is listed: %+v", d)
		}
	}

	// ten a minute
	c.t = c.t.Add(time.Hour)
	var busy bool
	for i := 0; i < 12; i++ {
		if _, _, err := s.Pending(HowCode, "x", ""); err == ErrBusy {
			busy = true
		}
	}
	if !busy {
		t.Error("no rate limit on code requests")
	}
}

// Step-up (0028): a device approves only one that came after its own session.
func TestApprovalNeedsAnOlderSession(t *testing.T) {
	s, _, c := newTest(t)
	_, old := s.Mint(HowLocal, "old")
	c.t = c.t.Add(time.Hour)
	_, pend, _ := s.Pending(HowCode, "new", "")
	c.t = c.t.Add(time.Minute)
	_, newer := s.Mint(HowLink, "newer")
	if _, err := s.ApproveCode(pend.Code, newer.ID); err == nil {
		t.Fatal("a newer session approved an older request")
	}
	if _, err := s.ApproveCode(pend.Code, old.ID); err != nil {
		t.Fatalf("an older session could not approve: %v", err)
	}
	_, p1, _ := s.Pending(HowCode, "p1", "")
	_, p2, _ := s.Pending(HowCode, "p2", "")
	if _, err := s.ApproveDevice(p2.ID, p1.ID); err == nil {
		t.Error("a device approved by a pending one")
	}
}

// Revoke ends the session, the devices it added, theirs, and blocks the nodes.
func TestRevokeCascadeAndNodeBlock(t *testing.T) {
	s, _, c := newTest(t)
	_, a := s.MintFor(HowTailnet, "A", "nA", "")
	c.t = c.t.Add(time.Second)
	sessB, b := s.MintFor(HowLink, "B", "", a.ID)
	_, cc := s.MintFor(HowLink, "C", "nC", b.ID)
	_, other := s.MintFor(HowLocal, "other", "", "")
	var heard []string
	s.OnRevoke(func(g Gone) { heard = g.Sessions })
	gone := s.Revoke(a.ID, "device:"+other.ID)
	if len(gone) != 3 || len(heard) != 3 {
		t.Fatalf("revoked %v, heard %v", gone, heard)
	}
	if _, ok := s.Lookup(sessB); ok {
		t.Error("the cascaded session still works")
	}
	if s.NodeState("nA") != "blocked" || s.NodeState("nC") != "blocked" {
		t.Error("the nodes are not blocked")
	}
	var left []string
	for _, d := range s.List() {
		left = append(left, d.ID)
	}
	if len(left) != 1 || left[0] != other.ID {
		t.Errorf("left %v (want only %s); cc=%s", left, other.ID, cc.ID)
	}
	if s.Revoke("dev_nope", "x") != nil {
		t.Error("revoked a device that is not there")
	}
}

// A V0.130 record (no node, no by, no pending) is read as it is, and its
// session works.
func TestV130RecordsAreUsedAsTheyAre(t *testing.T) {
	kv := &memKV{m: map[string]string{}}
	kv.m["auth.devices"] = `[{"id":"dev_old","name":"Chrome on Android","how":"tailnet","created":"2026-11-10T10:00:00Z","lastSeen":"2026-11-16T10:00:00Z","hash":"` + hash("cookie-value") + `"}]`
	c := &clock{t: time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)}
	s, err := Open(kv, c.now)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := s.Lookup("cookie-value")
	if !ok || d.ID != "dev_old" || d.Pending {
		t.Fatalf("%+v %v", d, ok)
	}
	s.BindNode("dev_old", "nPHONE", "phone.ts.net", true)
	if s.NodeState("nPHONE") != "approved" {
		t.Error("the phone's node is not approved after it signed in")
	}
}

// V0.devices-empty-audit: an install whose trail is empty sends [], not null;
// Settings -> Devices failed with "e is not iterable" on null.
func TestAnEmptyAuditIsAnEmptyList(t *testing.T) {
	s, _, _ := newTest(t)
	b, err := json.Marshal(s.Audit())
	if err != nil || string(b) != "[]" {
		t.Fatalf("audit of a fresh install = %s, %v; want []", b, err)
	}
}

// V0.one-device-per-browser (2): the requests a page sends together, none with
// the cookie, get one session and one device; so does a client that never keeps
// the cookie, however long it goes on. Once a browser has used the session, a
// later arrival without it is another browser and gets its own.
func TestTailnetEnrolReusesTheUnusedSession(t *testing.T) {
	s, _, c := newTest(t)
	s.ApproveNode("nBBB", "b.ts.net", "") // the owner's other nodes: sign-in is always required, so they were approved
	s.ApproveNode("nCCC", "c.ts.net", "")
	first, d, _ := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome on Android")
	for i := 0; i < 20; i++ {
		c.t = c.t.Add(time.Minute) // a probe each minute, no cookie
		if sess, d2, res := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome on Android"); res != EnrolSession || sess != first || d2.ID != d.ID {
			t.Fatalf("request %d got another session: %v %s", i, res, d2.ID)
		}
	}
	if n := len(s.Devices()); n != 1 {
		t.Fatalf("%d devices for one browser", n)
	}
	if other, d2, _ := s.EnrolTailnet("nAAA", "a.ts.net", "Firefox on Android"); other == first || d2.ID == d.ID {
		t.Fatal("another browser of the node got the same session")
	}
	if other, _, _ := s.EnrolTailnet("nBBB", "b.ts.net", "Chrome on Android"); other == first {
		t.Fatal("another node got the same session")
	}
	// A page's first requests: one comes back with the cookie while others
	// still arrive without it.
	page, _, _ := s.EnrolTailnet("nCCC", "c.ts.net", "Chrome on Android")
	c.t = c.t.Add(time.Second)
	if _, ok := s.Lookup(page); !ok {
		t.Fatal("the session does not work")
	}
	if again, _, _ := s.EnrolTailnet("nCCC", "c.ts.net", "Chrome on Android"); again != page {
		t.Fatal("a request of the same page, a moment after the first use, got another session")
	}
	if _, ok := s.Lookup(first); !ok { // the browser comes back with the cookie
		t.Fatal("the session does not work")
	}
	c.t = c.t.Add(2 * time.Minute)
	if again, _, _ := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome on Android"); again == first {
		t.Fatal("a used session was handed out again after the page's first minute")
	}
	// A revoked device's session is not handed out again (its node is blocked).
	s.Revoke(d.ID, "owner.sock")
	if sess, _, res := s.EnrolTailnet("nAAA", "a.ts.net", "Chrome on Android"); res != EnrolRefused || sess != "" {
		t.Fatalf("after a revoke: %v", res)
	}
}

// V0.one-device-per-browser (3): a tailnet session that no request ever came
// back with is removed after an hour, at the start and on the tick; a used one,
// one made another way and one that waits for approval stay. The first use is
// written at once, so a restart does not make a used session look unused.
func TestUnusedTailnetSessionsAreRemoved(t *testing.T) {
	s, kv, c := newTest(t)
	for i := 0; i < 50; i++ {
		s.Mint(HowTailnet, "A browser") // what every probe made before
	}
	used, _ := s.Mint(HowTailnet, "Chrome on Android")
	s.Mint(HowLocal, "laptop")
	c.t = c.t.Add(time.Minute)
	if _, ok := s.Lookup(used); !ok {
		t.Fatal("lookup")
	}
	if s.DropUnused() != 0 {
		t.Fatal("removed within the hour")
	}
	c.t = c.t.Add(2 * time.Hour)
	s2, err := Open(kv, c.now) // the upgrade
	if err != nil {
		t.Fatal(err)
	}
	ds := s2.Devices()
	if len(ds) != 2 {
		t.Fatalf("%d devices left, want the used one and the local one", len(ds))
	}
	if _, ok := s2.Lookup(used); !ok {
		t.Fatal("the used session was removed")
	}
	if a := s2.Audit(); len(a) != 1 || a[0].Event != "unused" || !strings.HasPrefix(a[0].Detail, "50 ") {
		t.Errorf("audit %+v", a)
	}
	s2.Mint(HowTailnet, "A browser")
	c.t = c.t.Add(2 * time.Hour)
	s2.DropUnused()
	if n := len(s2.Devices()); n != 2 {
		t.Fatalf("the tick left %d devices", n)
	}
}
