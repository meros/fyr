package session

import (
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/webauthn/softkey"
)

const (
	pkOrigin = "https://phone.example.ts.net"
	pkRP     = "phone.example.ts.net"
)

func cred(r softkey.Response) Credential { return Credential(r) }

// enrolled is a read-only phone with a passkey, signed in at s.
func enrolled(t *testing.T, s *Store) (*Device, *softkey.Key) {
	t.Helper()
	_, d := s.MintFor(HowTailnet, "Chrome on Android", "n1", "")
	if _, err := s.SetReadOnly(d.Client(), true, "owner.sock"); err != nil {
		t.Fatal(err)
	}
	k := softkey.New()
	ch := s.Challenge(d.Hash, PurposeEnrol)
	if _, err := s.Enrol(d, pkOrigin, pkRP, "Chrome on Android", cred(k.Create(ch, pkOrigin, pkRP))); err != nil {
		t.Fatalf("Enrol: %v", err)
	}
	return d, k
}

func unlock(s *Store, d *Device, k *softkey.Key) (time.Time, error) {
	ch := s.Challenge(d.Hash, PurposeUnlock)
	return s.Unlock(d, pkOrigin, pkRP, cred(k.Get(ch, pkOrigin, pkRP)))
}

// V0.passkey-unlock (0042 4, 5): a passkey is set up only inside the window a
// full client or the owner socket opened, by a read-only client, once per
// allow, with a challenge made for it.
func TestAnUnlockIsSetUpOnlyInsideItsWindow(t *testing.T) {
	s, _, c := newTest(t)
	_, d := s.MintFor(HowTailnet, "Chrome on Android", "n1", "")
	k := softkey.New()
	try := func() error {
		ch := s.Challenge(d.Hash, PurposeEnrol)
		_, err := s.Enrol(d, pkOrigin, pkRP, "x", cred(k.Create(ch, pkOrigin, pkRP)))
		return err
	}
	if err := try(); !errors.Is(err, ErrNoKeySetup) {
		t.Fatalf("a full client with no window: %v", err)
	}
	s.SetReadOnly(d.Client(), true, "owner.sock")
	c.t = c.t.Add(EnrolFor)
	if err := try(); !errors.Is(err, ErrNoEnrol) {
		t.Fatalf("after the window: %v", err)
	}
	s.AllowEnrol(d.Client(), "owner.sock")
	ch := s.Challenge(d.Hash, PurposeUnlock) // a challenge for another ceremony
	if _, err := s.Enrol(d, pkOrigin, pkRP, "x", cred(k.Create(ch, pkOrigin, pkRP))); !errors.Is(err, ErrChallenge) {
		t.Fatalf("an unlock's challenge: %v", err)
	}
	if err := try(); err != nil {
		t.Fatalf("inside the window: %v", err)
	}
	if err := try(); !errors.Is(err, ErrNoEnrol) {
		t.Fatalf("a second passkey on one allow: %v", err)
	}
	if v := s.List(); len(v) != 1 || len(v[0].Unlock) != 1 || v[0].Unlock[0] != pkRP {
		t.Fatalf("the row does not say unlock set up: %+v", v)
	}
	// The roster's switch opens the window here too: the press was a full
	// client's on another install.
	_, e := s.MintFor(HowTailnet, "Safari on iPhone", "n2", "")
	s.SyncReadOnly(func() []Switch { return []Switch{{ID: e.Client(), Name: "iphone", On: true}} })
	if s.EnrolUntil(e.Client()).IsZero() {
		t.Fatal("the roster's switch opened no window")
	}
}

// The grant: 5 minutes, not sliding, for the session that unlocked; it ends
// at Lock, at a change of the switch, at a sign-out, and by itself.
func TestAnUnlockLastsFiveMinutesAndEndsEarly(t *testing.T) {
	s, kv, c := newTest(t)
	d, k := enrolled(t, s)
	var mu sync.Mutex
	var locks []string
	s.OnLock(func(client string) { mu.Lock(); locks = append(locks, client); mu.Unlock() })
	until, err := unlock(s, d, k)
	if err != nil || !until.Equal(c.t.Add(UnlockFor)) {
		t.Fatalf("unlock: %v %v", until, err)
	}
	if _, ok := s.Unlocked(d.Hash); !ok {
		t.Fatal("not unlocked")
	}
	cookie2, _ := s.mintNode("Chrome on Android", "n1", "phone.example.ts.net")
	if _, ok := s.Unlocked(hash(cookie2)); ok {
		t.Fatal("another session of the phone is unlocked too")
	}
	c.t = c.t.Add(UnlockFor - time.Second)
	s.Lookup("") // use does not slide it
	if _, ok := s.Unlocked(d.Hash); !ok {
		t.Fatal("ended early")
	}
	c.t = c.t.Add(time.Second)
	if _, ok := s.Unlocked(d.Hash); ok {
		t.Fatal("still unlocked after 5 minutes")
	}

	unlock(s, d, k)
	if !s.Lock(d) {
		t.Fatal("Lock found nothing")
	}
	if _, ok := s.Unlocked(d.Hash); ok {
		t.Fatal("unlocked after Lock")
	}
	mu.Lock()
	if len(locks) != 1 || locks[0] != d.Client() {
		t.Errorf("OnLock heard %v", locks)
	}
	mu.Unlock()

	unlock(s, d, k)
	s.SetReadOnly(d.Client(), false, "owner.sock")
	s.SetReadOnly(d.Client(), true, "owner.sock")
	if _, ok := s.Unlocked(d.Hash); ok {
		t.Fatal("unlocked across a change of the switch")
	}

	// The passkey survives a restart; the grant does not.
	unlock(s, d, k)
	s2, err := Open(kv, c.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.Unlocked(d.Hash); ok {
		t.Fatal("a restart kept the unlock")
	}
	if _, err := unlock(s2, d, k); err != nil {
		t.Fatalf("the passkey after a restart: %v", err)
	}

	// A sign-out takes the passkey with it.
	s2.Revoke(d.Client(), "owner.sock")
	if len(s2.Passkeys(d.Client())) != 0 {
		t.Fatal("a signed-out client kept its passkey")
	}
	if _, ok := s2.Unlocked(d.Hash); ok {
		t.Fatal("a signed-out session is unlocked")
	}
}

// A counter that went back is refused and written down; five failed unlocks
// in 10 minutes lock the unlock for 10 minutes and tell who listens.
func TestFailedUnlocksLockTheUnlock(t *testing.T) {
	s, _, c := newTest(t)
	d, k := enrolled(t, s)
	if _, err := unlock(s, d, k); err != nil {
		t.Fatal(err)
	}
	k.Count = 0 // a clone that has not seen the last use
	if _, err := unlock(s, d, k); err == nil {
		t.Fatal("a counter that went back was taken")
	}
	found := false
	for _, a := range s.Audit() {
		found = found || a.Event == "unlock-counter"
	}
	if !found {
		t.Error("the counter is not in the audit trail")
	}
	var told []ClientRef
	s.OnUnlockLocked(func(c ClientRef) { told = append(told, c) })
	k.Count = 100
	for i := 0; i < 3; i++ { // with the counter's: five
		ch := s.Challenge(d.Hash, PurposeUnlock)
		if _, err := s.Unlock(d, pkOrigin, pkRP, cred(k.Get(ch, "https://evil.example", pkRP))); errors.Is(err, ErrUnlockLocked) {
			t.Fatalf("locked after %d", i+2)
		}
	}
	ch := s.Challenge(d.Hash, PurposeUnlock)
	if _, err := s.Unlock(d, pkOrigin, pkRP, cred(k.Get(make([]byte, 32), pkOrigin, pkRP))); !errors.Is(err, ErrUnlockLocked) {
		t.Fatalf("the fifth failure: %v (challenge %s)", err, base64.RawURLEncoding.EncodeToString(ch))
	}
	if len(told) != 1 || told[0].ID != d.Client() {
		t.Errorf("told %v", told)
	}
	if _, err := unlock(s, d, k); !errors.Is(err, ErrUnlockLocked) {
		t.Fatalf("the right passkey while locked: %v", err)
	}
	c.t = c.t.Add(blockFor)
	if _, err := unlock(s, d, k); err != nil {
		t.Fatalf("after 10 minutes: %v", err)
	}
}

// A passkey of one address does not unlock at another (0042 Consequences).
func TestAPasskeyBelongsToAnAddress(t *testing.T) {
	s, _, _ := newTest(t)
	d, k := enrolled(t, s)
	if ids := s.UnlockIDs(d.Client(), "phone.lan"); len(ids) != 0 {
		t.Fatalf("ids at another address: %v", ids)
	}
	ch := s.Challenge(d.Hash, PurposeUnlock)
	if _, err := s.Unlock(d, "https://phone.lan", "phone.lan", cred(k.Get(ch, "https://phone.lan", "phone.lan"))); !errors.Is(err, ErrNoPasskey) {
		t.Fatalf("another address: %v", err)
	}
}

// V0.readonly-reopens-setup: a press of read-only on a client that is
// read-only already opens its window again, as Allow unlock setup does. The
// roster's repeat of a switch opens nothing: it is no press.
func TestReadOnlyAgainOpensTheWindowAgain(t *testing.T) {
	s, _, c := newTest(t)
	_, d := s.MintFor(HowTailnet, "Chrome on Android", "n1", "")
	s.SyncReadOnly(func() []Switch { return []Switch{{ID: d.Client(), Name: "phone", On: true}} }) // switched on another install
	c.t = c.t.Add(EnrolFor)
	if !s.EnrolUntil(d.Client()).IsZero() {
		t.Fatal("the window outlived EnrolFor")
	}
	s.SyncReadOnly(func() []Switch { return []Switch{{ID: d.Client(), Name: "phone", On: true}} })
	if !s.EnrolUntil(d.Client()).IsZero() {
		t.Fatal("the roster's repeat opened a window")
	}
	if _, err := s.SetReadOnly(d.Client(), true, "owner.sock"); err != nil {
		t.Fatal(err)
	}
	if u := s.EnrolUntil(d.Client()); !u.Equal(c.t.Add(EnrolFor)) {
		t.Fatalf("read-only again: window until %v", u)
	}
	if v := s.List(); len(v) != 1 || !v[0].UnlockSetupUntil.Equal(c.t.Add(EnrolFor)) {
		t.Fatalf("the row does not show the window: %+v", v)
	}
}
