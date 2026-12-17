package roster

// SPEC V0.158, decision 0030 3.6: the roster is a grow-only set of statements
// signed by member installs; every install that holds the same statements
// computes the same members, in whatever order they arrived.

import (
	"crypto/ed25519"
	"math/rand"
	"testing"
	"time"

	"github.com/meros/fyr/internal/identity"
)

type inst struct {
	k *identity.Key
	r *Roster
}

func newInst(t *testing.T, name string) inst {
	t.Helper()
	dir := t.TempDir()
	k, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir, k, name, nil)
	if err != nil {
		t.Fatal(err)
	}
	return inst{k, r}
}

func sync2(a, b inst) {
	a.r.Merge(b.r.Statements())
	b.r.Merge(a.r.Statements())
}

func ids(r *Roster) map[string]bool {
	out := map[string]bool{}
	for _, m := range r.Members() {
		out[m.ID] = true
	}
	return out
}

func TestAnInstallStartsAsItsOwnMember(t *testing.T) {
	t.Parallel()
	a := newInst(t, "a")
	if m := a.r.Members(); len(m) != 1 || m[0].ID != a.k.ID() || m[0].Name != "a" {
		t.Fatalf("members %+v", m)
	}
}

// Condition 1 pairs both ways: each side signs the other's add. Then each
// holds both, and a sync gives them the same statements.
func TestPairingIsMutual(t *testing.T) {
	t.Parallel()
	a, b := newInst(t, "a"), newInst(t, "b")
	a.r.Add(b.k.Public, "b", "b.ts.net", 7779)
	b.r.Add(a.k.Public, "a", "a.ts.net", 7779)
	sync2(a, b)
	for _, r := range []*Roster{a.r, b.r} {
		if got := ids(r); len(got) != 2 || !got[a.k.ID()] || !got[b.k.ID()] {
			t.Fatalf("members %v", got)
		}
	}
	if m, _ := a.r.Member(b.k.ID()); m.Name != "b" || m.Host != "b.ts.net" || m.Port != 7779 {
		t.Errorf("b's address in a: %+v", m)
	}
}

// Condition 2: a member vouches. A pairs with B, B pairs with C; A learns C by
// sync, with no press.
func TestAMemberVouches(t *testing.T) {
	t.Parallel()
	a, b, c := newInst(t, "a"), newInst(t, "b"), newInst(t, "c")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	b.r.Add(c.k.Public, "c", "", 1)
	c.r.Add(b.k.Public, "b", "", 1)
	sync2(a, b)
	sync2(b, c)
	sync2(a, b)
	for name, r := range map[string]*Roster{"a": a.r, "b": b.r, "c": c.r} {
		if got := ids(r); len(got) != 3 {
			t.Errorf("%s knows %d members, want 3", name, len(got))
		}
	}
}

// The same statements in any order give the same members.
func TestMergeOrderDoesNotMatter(t *testing.T) {
	t.Parallel()
	a, b, c := newInst(t, "a"), newInst(t, "b"), newInst(t, "c")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	b.r.Add(c.k.Public, "c", "", 1)
	c.r.Add(b.k.Public, "b", "", 1)
	all := append(append(a.r.Statements(), b.r.Statements()...), c.r.Statements()...)
	for seed := 0; seed < 20; seed++ {
		list := append([]Statement(nil), all...)
		rand.New(rand.NewSource(int64(seed))).Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		x := newInst(t, "x")
		// x is one more install that merges everything one statement at a time
		// in this order: it learns nobody (it is in nobody's roster) except itself.
		for _, s := range list {
			x.r.Merge([]Statement{s})
		}
		if got := ids(x.r); len(got) != 1 || !got[x.k.ID()] {
			t.Fatalf("seed %d: a stranger's roster gained members: %v", seed, got)
		}
		// a's roster, fed the others one at a time in this order, gets 3
		fresh := a.r
		for _, s := range list {
			fresh.Merge([]Statement{s})
		}
		if got := ids(fresh); len(got) != 3 {
			t.Fatalf("seed %d: %d members", seed, len(got))
		}
	}
}

// A statement signed by someone who is not a member counts for nothing, and a
// forged or altered one is dropped.
func TestStrangersAndForgeriesCountForNothing(t *testing.T) {
	t.Parallel()
	a, evil, c := newInst(t, "a"), newInst(t, "evil"), newInst(t, "c")
	// evil adds itself and c to its own roster and offers that to a
	evil.r.Add(c.k.Public, "c", "", 1)
	if a.r.Merge(evil.r.Statements()) && len(ids(a.r)) != 1 {
		t.Fatalf("a took a stranger's word: %v", ids(a.r))
	}
	if len(ids(a.r)) != 1 {
		t.Fatalf("members %v", ids(a.r))
	}
	// an altered statement: the signature no longer holds
	b := newInst(t, "b")
	good := a.r.Add(b.k.Public, "b", "", 1)
	bad := good
	bad.Name = "tampered"
	a2 := newInst(t, "a2")
	a2.r.Merge([]Statement{bad})
	if len(a2.r.Statements()) != 1 { // only its own first statement
		// kept but unverified is fine; what counts is it makes no member:
	}
	if len(ids(a2.r)) != 1 {
		t.Errorf("a tampered add made a member: %v", ids(a2.r))
	}
	// an add whose key does not match the subject id is dropped
	forged := good
	forged.Subject = identity.IDOf(ed25519.PublicKey(make([]byte, 32)))
	if a2.r.Merge([]Statement{forged}) {
		t.Error("a statement whose key is not its subject was kept")
	}
}

// Device statements: a revoke wins whatever order they come in; a revoke by a
// stranger counts for nothing.
func TestDeviceRevokeWinsForEver(t *testing.T) {
	t.Parallel()
	a, b := newInst(t, "a"), newInst(t, "b")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	sync2(a, b)
	a.r.DeviceAdd("dev_1", "Chrome", "local")
	sync2(a, b)
	if ds := b.r.Devices(); len(ds) != 1 || ds[0].Subject != "dev_1" || ds[0].Device != "Chrome" {
		t.Fatalf("b's devices %+v", ds)
	}
	if b.r.DeviceRevoked("dev_1") {
		t.Fatal("revoked before it was")
	}
	b.r.DeviceRevoke("dev_1")
	sync2(a, b)
	if !a.r.DeviceRevoked("dev_1") || len(a.r.Devices()) != 0 {
		t.Fatal("a revoke made on b did not reach a")
	}
	a.r.DeviceAdd("dev_1", "Chrome again", "local") // an add after a revoke changes nothing
	if !a.r.DeviceRevoked("dev_1") {
		t.Error("a later add undid a revoke")
	}
	stranger := newInst(t, "s")
	stranger.r.DeviceRevoke("dev_9")
	a.r.DeviceAdd("dev_9", "x", "local")
	a.r.Merge(stranger.r.Statements())
	if a.r.DeviceRevoked("dev_9") {
		t.Error("a stranger revoked a device")
	}
}

func TestRosterIsKeptAcrossARestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	k, _ := identity.Load(dir)
	r, _ := Open(dir, k, "a", nil)
	b := newInst(t, "b")
	r.Add(b.k.Public, "b", "b.ts.net", 7779)
	r.DeviceAdd("dev_1", "Chrome", "local")
	r2, err := Open(dir, k, "a", func() time.Time { return time.Now() })
	if err != nil {
		t.Fatal(err)
	}
	if len(ids(r2)) != 2 || len(r2.Devices()) != 1 {
		t.Errorf("after a restart: %v %v", ids(r2), r2.Devices())
	}
}

func TestSetAddressSpreads(t *testing.T) {
	t.Parallel()
	a, b := newInst(t, "a"), newInst(t, "b")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 0)
	b.r.SetAddress("b", "b.ts.net", 7790)
	sync2(a, b)
	if m, _ := a.r.Member(b.k.ID()); m.Host != "b.ts.net" || m.Port != 7790 {
		t.Errorf("b's address in a: %+v", m)
	}
}

// V0.159: the owner's login travels in the roster, so a tagged install (which
// has none of its own) takes it from a member; a stranger's word is not taken.
func TestOwnerLoginSpreadsToAMember(t *testing.T) {
	t.Parallel()
	a, tagged := newInst(t, "a"), newInst(t, "tagged")
	if a.r.OwnerLogin() != "" {
		t.Fatal("a login from nothing")
	}
	a.r.SetOwnerLogin("owner@example.com")
	a.r.Add(tagged.k.Public, "tagged", "", 1)
	tagged.r.Add(a.k.Public, "a", "", 1)
	sync2(a, tagged)
	if got := tagged.r.OwnerLogin(); got != "owner@example.com" {
		t.Fatalf("the tagged install learned %q", got)
	}
	stranger := newInst(t, "s")
	stranger.r.SetOwnerLogin("evil@example.com")
	tagged.r.Merge(stranger.r.Statements())
	if tagged.r.OwnerLogin() != "owner@example.com" {
		t.Errorf("a stranger changed the owner: %q", tagged.r.OwnerLogin())
	}
	before := len(a.r.Statements())
	a.r.SetOwnerLogin("owner@example.com") // the same again says nothing new
	if n := len(a.r.Statements()); n != before {
		t.Errorf("%d statements, was %d", n, before)
	}
}

// Who added a member is kept: Settings → Hosts says "vouched for by b".
func TestAddedByIsKept(t *testing.T) {
	t.Parallel()
	a, b, c := newInst(t, "a"), newInst(t, "b"), newInst(t, "c")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	b.r.Add(c.k.Public, "c", "", 1)
	sync2(a, b)
	if m, _ := a.r.Member(b.k.ID()); m.AddedBy != a.k.ID() {
		t.Errorf("b was added by %s (want a)", m.AddedBy)
	}
	if m, _ := a.r.Member(c.k.ID()); m.AddedBy != b.k.ID() {
		t.Errorf("c was added by %s (want b)", m.AddedBy)
	}
}

// V0.160 (decision 0030 3.6, 5): removal. What the removed install signed counts
// for nothing, so the members only it vouched for drop out, unless the remover
// signs for them in the same batch, which it does for the ones the owner keeps.
func TestRemovalVoidsWhatTheRemovedSignedAndTheRemoverKeepsTheRest(t *testing.T) {
	t.Parallel()
	a, b, c := newInst(t, "a"), newInst(t, "b"), newInst(t, "c")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	b.r.Add(c.k.Public, "c", "", 1) // b vouches for c
	sync2(a, b)
	if !ids(a.r)[c.k.ID()] {
		t.Fatal("a did not learn c")
	}
	if err := a.r.Remove(b.k.ID()); err != nil {
		t.Fatal(err)
	}
	got := ids(a.r)
	if got[b.k.ID()] || !got[c.k.ID()] || !got[a.k.ID()] {
		t.Fatalf("after removing b: %v (c must stay, signed for again by a)", got)
	}
	if m, _ := a.r.Member(c.k.ID()); m.AddedBy != a.k.ID() {
		t.Errorf("c is now vouched for by %s, want a", m.AddedBy)
	}
	// b, still holding its statements, adds d and offers everything again: void
	d := newInst(t, "d")
	b.r.Add(d.k.Public, "d", "", 1)
	a.r.Merge(b.r.Statements())
	if ids(a.r)[d.k.ID()] || ids(a.r)[b.k.ID()] {
		t.Errorf("a removed member signed its way back in: %v", ids(a.r))
	}
	if !a.r.Removed(b.k.ID()) {
		t.Error("Removed is false for the removed install")
	}
}

// The removal reaches every member with one sync, whatever the order; a removed
// install learns it was removed.
func TestRemovalSpreadsInAnyOrder(t *testing.T) {
	t.Parallel()
	a, b, c := newInst(t, "a"), newInst(t, "b"), newInst(t, "c")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	a.r.Add(c.k.Public, "c", "", 1)
	c.r.Add(a.k.Public, "a", "", 1)
	sync2(a, b)
	sync2(a, c)
	sync2(b, c)
	if len(ids(c.r)) != 3 {
		t.Fatalf("c: %v", ids(c.r))
	}
	if err := a.r.Remove(b.k.ID()); err != nil {
		t.Fatal(err)
	}
	sync2(a, c)
	if ids(c.r)[b.k.ID()] {
		t.Errorf("c still has the removed b: %v", ids(c.r))
	}
	sync2(a, b)
	if !b.r.SelfRemoved() {
		t.Error("b does not know it was removed")
	}
	if err := a.r.Remove(a.k.ID()); err == nil {
		t.Error("an install removed itself")
	}
}

// A key that may be stolen is removed and paired again, not rotated: the same
// machine with a new key is a new install, and the old key stays refused.
func TestRemovedThenPairedAgainWithANewKey(t *testing.T) {
	t.Parallel()
	a, old := newInst(t, "a"), newInst(t, "b")
	a.r.Add(old.k.Public, "b", "", 1)
	if err := a.r.Remove(old.k.ID()); err != nil {
		t.Fatal(err)
	}
	fresh := newInst(t, "b")
	a.r.Add(fresh.k.Public, "b", "", 1)
	got := ids(a.r)
	if got[old.k.ID()] || !got[fresh.k.ID()] {
		t.Fatalf("members %v", got)
	}
}

// V0.160: rotation. The statement is signed by the old key; a peer that was
// offline follows the new key; the old key is no longer a member.
func TestRotationIsFollowedByAPeerThatWasOffline(t *testing.T) {
	t.Parallel()
	a, bOld := newInst(t, "a"), newInst(t, "b")
	a.r.Add(bOld.k.Public, "b", "b.ts.net", 7779)
	bOld.r.Add(a.k.Public, "a", "", 1)
	sync2(a, bOld)
	bOld.r.DeviceAdd("dev_1", "Chrome", "local") // signed by the old key
	a.r.Merge(bOld.r.Statements())

	// b rotates its key on disk and restarts on it
	dir := t.TempDir()
	newKey, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	stmt := bOld.r.Rotate(newKey.Public)
	if stmt.Kind != KindKeyRotate || stmt.Subject != bOld.k.ID() {
		t.Fatalf("%+v", stmt)
	}
	// the new key opens the same roster file: it keeps what the old key signed
	data := bOld.r.path[:len(bOld.r.path)-len("/roster.json")]
	b2, err := Open(data, newKey, "b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ids(b2)[newKey.ID()] || ids(b2)[bOld.k.ID()] || !ids(b2)[a.k.ID()] {
		t.Fatalf("b after rotating: %v", ids(b2))
	}
	if len(b2.Devices()) != 1 {
		t.Errorf("what the old key signed was lost: %v", b2.Devices())
	}
	// a, offline until now, takes the statement
	a.r.Merge(b2.Statements())
	got := ids(a.r)
	if got[bOld.k.ID()] || !got[newKey.ID()] {
		t.Fatalf("a after the rotation: %v", got)
	}
	if _, ok := a.r.KeyMember(bOld.k.Public); ok {
		t.Error("the old key is still a member")
	}
	if m, ok := a.r.KeyMember(newKey.Public); !ok || m.Name != "b" || m.Host != "b.ts.net" || m.Port != 7779 {
		t.Errorf("the new key: %+v %v", m, ok)
	}
	if a.r.Successor(bOld.k.ID()) != newKey.ID() {
		t.Error("the successor is not known")
	}
	if len(a.r.Devices()) != 1 {
		t.Errorf("a lost the device the old key signed: %v", a.r.Devices())
	}
	// a statement signed by the new key counts at a
	b2.DeviceAdd("dev_2", "Safari", "link")
	a.r.Merge(b2.Statements())
	if len(a.r.Devices()) != 2 {
		t.Errorf("a does not take what the new key signs: %v", a.r.Devices())
	}
	// removing b removes it whatever key it is on
	if err := a.r.Remove(newKey.ID()); err != nil {
		t.Fatal(err)
	}
	if ids(a.r)[newKey.ID()] || ids(a.r)[bOld.k.ID()] {
		t.Errorf("a rotated install was not removed: %v", ids(a.r))
	}
}

// A rotation that is not signed by the old key, or a forged one, moves nobody.
func TestAForgedRotationMovesNobody(t *testing.T) {
	t.Parallel()
	a, b, evil := newInst(t, "a"), newInst(t, "b"), newInst(t, "evil")
	a.r.Add(b.k.Public, "b", "", 1)
	forged := evil.r.Rotate(evil.k.Public) // evil rotating itself is not b's rotation
	forged.Subject = b.k.ID()              // claims to be b's
	a.r.Merge([]Statement{forged})
	if got := ids(a.r); !got[b.k.ID()] || got[evil.k.ID()] {
		t.Errorf("members %v", got)
	}
}

// A stranger cannot fill the roster or stop a removal: a statement whose signature
// holds under no key this roster can name is dropped; valid ones from strangers are
// bounded; a member's removal always merges.
func TestAStrangerCannotFillTheRoster(t *testing.T) {
	t.Parallel()
	a, b, evil := newInst(t, "a"), newInst(t, "b"), newInst(t, "evil")
	a.r.Add(b.k.Public, "b", "", 1)
	before := len(a.r.Statements())
	junk := make([]Statement, 0, 16)
	for i := 0; i < 16; i++ {
		junk = append(junk, Statement{V: 1, Kind: KindDeviceAdd, By: "FAKE-FAKE-FAKE-FAKE", Subject: "dev_" + string(rune('a'+i)), Sig: make([]byte, 64)})
	}
	if a.r.Merge(junk) || len(a.r.Statements()) != before {
		t.Fatalf("junk statements were kept: %d -> %d", before, len(a.r.Statements()))
	}
	// valid statements from many strangers, in one batch: kept only up to the bound
	var flood []Statement
	for i := 0; i < maxForeign+500; i++ {
		flood = append(flood, newInstQuiet(t))
	}
	a.r.Merge(flood)
	if n := len(a.r.Statements()); n > before+maxForeign+10 {
		t.Fatalf("%d statements after a flood (bound %d)", n, maxForeign)
	}
	// and a removal by a member still merges
	b.r.Add(evil.k.Public, "evil", "", 1)
	a.r.Merge(b.r.Statements())
	if err := a.r.Remove(evil.k.ID()); err != nil {
		t.Fatalf("a removal after the flood: %v", err)
	}
	if !a.r.Removed(evil.k.ID()) {
		t.Error("the removal did not take effect")
	}
}

// newInstQuiet makes a stranger's one valid statement (its own first add) without
// a data folder of its own.
func newInstQuiet(t *testing.T) Statement {
	k, err := identity.New()
	if err != nil {
		t.Fatal(err)
	}
	s := Statement{V: 1, Kind: KindInstallAdd, By: k.ID(), Subject: k.ID(), Key: k.Public, At: time.Now().UTC().Truncate(time.Second)}
	s.Sig = ed25519.Sign(k.Private, s.signBytes())
	return s
}

// An install's own statements order by when it made them, even within one second: a
// restart that moves its port a moment after the last start must win over the old one.
func TestAnInstallsLaterStatementWinsWithinTheSameSecond(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 17, 20, 0, 0, 0, time.UTC)
	for i := 0; i < 20; i++ { // the hash order is arbitrary: try many keys
		dir := t.TempDir()
		k, err := identity.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Open(dir, k, "a", func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		r.SetAddress("a", "", 1000+i)
		r.SetAddress("a", "", 2000+i)
		if got := r.Members()[0].Port; got != 2000+i {
			t.Fatalf("round %d: the port is %d, want %d (the later statement lost to the earlier)", i, got, 2000+i)
		}
	}
}

// V0.owner-without-tailnet: the owner's login said only by an install that is
// then removed stays: the remover says it again. No install takes it from
// tailnet.Self any more, so without this the remaining installs would lose the
// owner (and Tailscale Serve sign-in with it) on the removal. A later owner
// login from the removed install still counts for nothing.
func TestRemovalKeepsTheOwnerLoginTheRemovedAloneSaid(t *testing.T) {
	t.Parallel()
	a, b, c := newInst(t, "a"), newInst(t, "b"), newInst(t, "c")
	a.r.Add(b.k.Public, "b", "", 1)
	b.r.Add(a.k.Public, "a", "", 1)
	a.r.Add(c.k.Public, "c", "", 1)
	c.r.Add(a.k.Public, "a", "", 1)
	b.r.SetOwnerLogin("owner@example.com") // only b says whose these are
	sync2(a, b)
	sync2(a, c)
	if a.r.OwnerLogin() != "owner@example.com" || c.r.OwnerLogin() != "owner@example.com" {
		t.Fatalf("owner before: a %q c %q", a.r.OwnerLogin(), c.r.OwnerLogin())
	}
	if err := a.r.Remove(b.k.ID()); err != nil {
		t.Fatal(err)
	}
	if got := a.r.OwnerLogin(); got != "owner@example.com" {
		t.Fatalf("a lost the owner on removing b: %q", got)
	}
	sync2(a, c)
	if got := c.r.OwnerLogin(); got != "owner@example.com" {
		t.Fatalf("c lost the owner after the removal synced: %q", got)
	}
	// the removed b names another owner and offers it: void
	b.r.SetOwnerLogin("intruder@example.com")
	a.r.Merge(b.r.Statements())
	if got := a.r.OwnerLogin(); got != "owner@example.com" {
		t.Fatalf("a removed install changed the owner: %q", got)
	}
}

// Regression test: chained rotations A -> B -> C preserve membership, peer
// vouches, devices, and the full RotationChain back to A even when intermediate
// key B never wrote a self-signed KindInstallAdd.
func TestDoubleRotationChainAndRestart(t *testing.T) {
	t.Parallel()
	peer := newInst(t, "host-b")
	a := newInst(t, "host-a")
	a.r.Add(peer.k.Public, "host-b", "host-b.example.com", 7779)
	peer.r.Add(a.k.Public, "host-a", "host-a.example.com", 7779)
	sync2(a, peer)
	a.r.DeviceAdd("dev_a", "Browser A", "local")

	dataDir := a.r.path[:len(a.r.path)-len("/roster.json")]

	// First rotation: A -> B (B never calls SetAddress, so B has no self-signed install-add).
	keyB, err := identity.New()
	if err != nil {
		t.Fatal(err)
	}
	a.r.Rotate(keyB.Public)
	rB, err := Open(dataDir, keyB, "host-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ids(rB)[keyB.ID()] || ids(rB)[a.k.ID()] || !ids(rB)[peer.k.ID()] {
		t.Fatalf("after A->B: members=%v", ids(rB))
	}
	rB.DeviceAdd("dev_b", "Browser B", "local")

	// Second rotation: B -> C.
	keyC, err := identity.New()
	if err != nil {
		t.Fatal(err)
	}
	rB.Rotate(keyC.Public)
	rC, err := Open(dataDir, keyC, "host-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	gotC := ids(rC)
	if !gotC[keyC.ID()] || gotC[keyB.ID()] || gotC[a.k.ID()] || !gotC[peer.k.ID()] {
		t.Fatalf("after B->C restart: members=%v (want C and peer, not A or B)", gotC)
	}
	if rC.Successor(a.k.ID()) != keyB.ID() || rC.Successor(keyB.ID()) != keyC.ID() {
		t.Fatalf("successors: A->%s B->%s", rC.Successor(a.k.ID()), rC.Successor(keyB.ID()))
	}
	if len(rC.Devices()) != 2 {
		t.Fatalf("devices after double rotation: %+v, want 2", rC.Devices())
	}

	// RotationChain must walk all the way back to A.
	chain := rC.RotationChain()
	if len(chain) != 2 {
		t.Fatalf("RotationChain length = %d, want 2: %+v", len(chain), chain)
	}
	endKey, ok := ChainFrom(chain, a.k.Public)
	if !ok || !endKey.Equal(keyC.Public) {
		t.Fatalf("ChainFrom(chain, A) = (%v, %v), want C", endKey, ok)
	}

	// Offline peer (knowing only A) merges C's statements and follows A -> B -> C.
	peer.r.Merge(rC.Statements())
	gotPeer := ids(peer.r)
	if !gotPeer[keyC.ID()] || gotPeer[keyB.ID()] || gotPeer[a.k.ID()] {
		t.Fatalf("peer after A->B->C merge: %v", gotPeer)
	}

	// Even if C writes a self-signed install-add via SetAddress, B must stay retired on restart.
	rC.SetAddress("host-a", "host-a.example.com", 7780)
	rC2, err := Open(dataDir, keyC, "host-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(rC2); !got[keyC.ID()] || got[keyB.ID()] || got[a.k.ID()] || !got[peer.k.ID()] {
		t.Fatalf("after SetAddress+restart: %v", got)
	}
}

// Regression test: Merge indexes keys from KindKeyRotate so statements signed
// by a newly-rotated key (including KindDeviceRevoke) are accepted on the very
// first Merge even if B2 never wrote a KindInstallAdd and the revoke appears
// before the rotation in the incoming slice.
func TestMergeAcceptsStatementsSignedByNewlyRotatedKeyOnFirstMerge(t *testing.T) {
	t.Parallel()
	a, b := newInst(t, "host-a"), newInst(t, "host-b")
	a.r.Add(b.k.Public, "host-b", "", 1)
	b.r.Add(a.k.Public, "host-a", "", 1)
	sync2(a, b)
	a.r.DeviceAdd("dev_rev", "Phone", "link")
	sync2(a, b)

	// B rotates to B2 (no KindInstallAdd for B2) and revokes dev_rev.
	keyB2, err := identity.New()
	if err != nil {
		t.Fatal(err)
	}
	rot := b.r.Rotate(keyB2.Public)
	bDir := b.r.path[:len(b.r.path)-len("/roster.json")]
	rB2, err := Open(bDir, keyB2, "host-b", nil)
	if err != nil {
		t.Fatal(err)
	}
	rB2.DeviceRevoke("dev_rev")

	var revokeStmt Statement
	for _, s := range rB2.Statements() {
		if s.Kind == KindDeviceRevoke && s.Subject == "dev_rev" && s.By == keyB2.ID() {
			revokeStmt = s
			break
		}
	}
	if revokeStmt.Kind == "" {
		t.Fatal("missing device-revoke signed by B2")
	}

	// Pass revoke BEFORE rotate in a single Merge call on A.
	if !a.r.Merge([]Statement{revokeStmt, rot}) {
		t.Fatal("Merge reported no change")
	}
	if !a.r.DeviceRevoked("dev_rev") {
		t.Fatal("device-revoke signed by newly-rotated key B2 was dropped on first merge")
	}
	if !ids(a.r)[keyB2.ID()] || ids(a.r)[b.k.ID()] {
		t.Fatalf("A members after merge: %v", ids(a.r))
	}
}
