package session

import (
	"testing"
	"time"
)

// V0.readonly-default (decision 0042 Amendment 1 (2)): a new phone or tablet
// starts read-only, with its window to set up the unlock open; a computer
// starts full; a client that exists keeps what it is.
func TestANewPhoneStartsReadOnly(t *testing.T) {
	s, _, c := newTest(t)
	_, owner := s.Mint(HowLocal, "Chrome on Linux · laptop")
	c.t = c.t.Add(time.Minute)

	_, p, _ := s.Pending(HowCode, "Chrome on Android", "")
	d, err := s.ApproveCode(p.Code, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !s.ReadOnly(d.Client()) || s.EnrolUntil(d.Client()).IsZero() {
		t.Fatal("an approved Android phone is not read-only with its window open")
	}

	_, pc, _ := s.Pending(HowCode, "Firefox on Linux", "")
	if d, _ := s.ApproveCode(pc.Code, owner.ID); s.ReadOnly(d.Client()) {
		t.Fatal("a computer started read-only")
	}

	// An iPad whose browser says Mac: tailscaled says iOS.
	_, ip, _ := s.EnrolTailnet("nIPAD", "ipad.ts.net", "Safari on macOS")
	s.MarkPhone(ip.ID)
	if d, _ := s.ApproveDevice(ip.ID, ""); !s.ReadOnly(d.Client()) {
		t.Fatal("a node tailscaled calls iOS started full")
	}
	// The owner switches it to full; its next session is the same client and stays full.
	s.SetReadOnly(NodeClient("nIPAD"), false, "owner.sock")
	if _, _, res := s.EnrolTailnet("nIPAD", "ipad.ts.net", "Chrome on iPad"); res != EnrolSession || s.ReadOnly(NodeClient("nIPAD")) {
		t.Fatal("a known client's new session made it read-only again")
	}

	// A link a full device made, opened on a phone.
	tok := s.OnceFor(HowLink, "phone", owner.ID, 600e9)
	_, l, err := s.Redeem(tok, "", "Safari on iPhone")
	if err != nil || !s.ReadOnly(l.Client()) {
		t.Fatalf("a phone from a link: %v %v", err, s.ReadOnly(l.Client()))
	}
	found := false
	for _, a := range s.Audit() {
		found = found || a.Event == "new-phone"
	}
	if !found {
		t.Error("the default is not in the audit trail")
	}
}

// The first device of an empty install is let in with no press (Q4): it stays
// full, so the owner is never left with only a read-only device.
func TestTheFirstDeviceStaysFull(t *testing.T) {
	s, _, _ := newTest(t)
	if _, d, res := s.EnrolTailnet("nA", "a.ts.net", "Chrome on Android"); res != EnrolSession || s.ReadOnly(d.Client()) {
		t.Fatal("the first device of an empty install started read-only")
	}
}

// A phone already signed in on another install is not new: approving its
// first session here leaves it as the roster has it.
func TestAPhoneKnownElsewhereIsNotNew(t *testing.T) {
	s, _, c := newTest(t)
	_, owner := s.Mint(HowLocal, "laptop")
	c.t = c.t.Add(time.Minute)
	s.SetRemote(func() []Remote {
		return []Remote{{ClientRef: ClientRef{ID: NodeClient("nPH"), Name: "phone", How: HowTailnet}, Hosts: []string{"a"}}}
	})
	_, p, _ := s.EnrolTailnet("nPH", "phone.ts.net", "Chrome on Android")
	if d, err := s.ApproveDevice(p.ID, owner.ID); err != nil || s.ReadOnly(d.Client()) {
		t.Fatalf("a phone signed in at another install started read-only here: %v", err)
	}
}

// The machine's own sessions (fyr open, the desktop apps) never start
// read-only, whatever their browser says; nor does a session of a client that
// exists, however it signs in again.
func TestTheMachinesOwnSessionsStayFull(t *testing.T) {
	s, _, c := newTest(t)
	for _, agent := range []string{"Safari on macOS · FyrDesktop/mac", "Safari on iPad", "Chrome on Android"} {
		tok := s.OnceFor(HowLocal, "desktop", "", 600e9)
		if _, d, err := s.Redeem(tok, "", agent); err != nil || s.ReadOnly(d.Client()) {
			t.Fatalf("a session the owner socket made (%s) started read-only: %v", agent, err)
		}
	}
	_, owner := s.Mint(HowLocal, "laptop")
	c.t = c.t.Add(time.Minute)
	// A phone signed in before this build was approved as a full client (the
	// default did not exist): its next sessions keep writing, whatever they say.
	_, old, _ := s.EnrolTailnet("nOLD", "old.ts.net", "Chrome on Linux")
	if d, err := s.ApproveDevice(old.ID, owner.ID); err != nil || s.ReadOnly(d.Client()) {
		t.Fatalf("approve: %v", err)
	}
	if _, d, res := s.EnrolTailnet("nOLD", "old.ts.net", "Firefox on Android"); res != EnrolSession || s.ReadOnly(d.Client()) {
		t.Fatalf("a phone in use before the default started read-only: %v", res)
	}
}
