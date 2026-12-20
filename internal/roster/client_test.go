package roster

import (
	"testing"
	"time"
)

func clientOf(r *Roster, id string) Client {
	for _, c := range r.Clients() {
		if c.ID == id {
			return c
		}
	}
	return Client{}
}

// V0.one-client-per-device (3): the latest word on a client counts on every
// install, in any order of arrival, and also when its clock is behind.
func TestTheLatestWordOnAClientCounts(t *testing.T) {
	a, b := newInst(t, "a"), newInst(t, "b")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	sync := func() { a.r.Merge(b.r.Statements()); b.r.Merge(a.r.Statements()) }
	const id = "node:nPHONE"
	a.r.DeviceAdd(id, "phone", "tailnet")
	a.r.SetClient(id, "phone", "tailnet", true)
	a.r.SetClient(id, "phone", "tailnet", true)
	sync()
	if c := clientOf(b.r, id); len(c.Installs) != 1 || c.Installs[0] != a.k.ID() || c.Name != "phone" || c.Ruled {
		t.Fatalf("b: %+v", c)
	}
	b.r.BlockClient(id, "phone")
	sync()
	if !a.r.DeviceRevoked(id) || len(a.r.Devices()) != 0 {
		t.Fatal("a takes a client b signed out")
	}
	// a's clock is an hour behind b's: its allow still comes after b's block.
	real := a.r.now
	a.r.now = func() time.Time { return real().Add(-time.Hour) }
	a.r.AllowClient(id, "phone")
	sync()
	for n, r := range map[string]*Roster{"a": a.r, "b": b.r} {
		if r.DeviceRevoked(id) || len(r.Devices()) != 1 {
			t.Errorf("%s: the allow did not count", n)
		}
	}
	a.r.SetClient(id, "phone", "tailnet", false)
	sync()
	if c := clientOf(b.r, id); len(c.Installs) != 0 {
		t.Errorf("b still lists it at %v", c.Installs)
	}
}

// A removed install's block holds; its allow does not bring a client back.
func TestAClientsBlockOutlivesTheInstallThatSaidIt(t *testing.T) {
	a, b := newInst(t, "a"), newInst(t, "b")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	b.r.BlockClient("node:n1", "one")
	a.r.BlockClient("node:n2", "two")
	b.r.Merge(a.r.Statements())
	b.r.AllowClient("node:n2", "two")
	a.r.Merge(b.r.Statements())
	if !a.r.DeviceRevoked("node:n1") || a.r.DeviceRevoked("node:n2") {
		t.Fatal("the fixture")
	}
	if err := a.r.Remove(b.k.ID()); err != nil {
		t.Fatal(err)
	}
	if !a.r.DeviceRevoked("node:n1") || !a.r.DeviceRevoked("node:n2") {
		t.Errorf("after the removal: n1 %v, n2 %v (want both refused)", a.r.DeviceRevoked("node:n1"), a.r.DeviceRevoked("node:n2"))
	}
}
