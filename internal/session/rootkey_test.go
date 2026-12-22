package session

import (
	"errors"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/webauthn/softkey"
)

func makeRootKey(s *Store, d *Device, k *softkey.Key, purpose string) (RootKey, error) {
	ch := s.Challenge(d.Hash, purpose)
	return s.MakeRootKey(d, pkOrigin, pkRP, cred(k.Create(ch, pkOrigin, pkRP)))
}

// V0.root-key (0051 3): any signed-in client, a read-only one too, makes a
// Run as root key with a challenge made for it; the front keeps its public
// half, apart from the client's unlock, and it survives a restart.
func TestAClientMakesARootKeyApartFromItsUnlock(t *testing.T) {
	s, kv, c := newTest(t)
	d, unlockKey := enrolled(t, s) // a read-only phone with an unlock
	k := softkey.New()
	if _, err := makeRootKey(s, d, k, PurposeEnrol); !errors.Is(err, ErrChallenge) {
		t.Fatalf("an enrol challenge made a root key: %v", err)
	}
	rk, err := makeRootKey(s, d, k, PurposeRootKey)
	if err != nil {
		t.Fatal(err)
	}
	if rk.RPID != pkRP || rk.Origin != pkOrigin || rk.Client != d.Client() || !strings.HasSuffix(rk.Name, " · "+pkRP) || rk.Key == "" {
		t.Fatalf("root key %+v", rk)
	}
	if _, err := makeRootKey(s, d, k, PurposeRootKey); err == nil {
		t.Fatal("the same credential was kept twice")
	}
	// The challenge is used up.
	ch := s.Challenge(d.Hash, PurposeRootKey)
	s.MakeRootKey(d, pkOrigin, pkRP, cred(softkey.New().Create(ch, pkOrigin, pkRP)))
	if _, err := s.MakeRootKey(d, pkOrigin, pkRP, cred(softkey.New().Create(ch, pkOrigin, pkRP))); !errors.Is(err, ErrChallenge) {
		t.Fatalf("a challenge used twice: %v", err)
	}
	// The root key is no unlock key.
	if _, err := s.Unlock(d, pkOrigin, pkRP, cred(k.Get(s.Challenge(d.Hash, PurposeUnlock), pkOrigin, pkRP))); err == nil {
		t.Fatal("a root key unlocked writes")
	}
	if _, err := unlock(s, d, unlockKey); err != nil {
		t.Fatalf("the unlock key: %v", err)
	}
	s2, err := Open(kv, c.now)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.RootKeys(d.Client()); len(got) != 2 || got[0].ID != rk.ID {
		t.Fatalf("after a restart: %+v", got)
	}
	if !s2.ForgetRootKey(rk.ID, "owner.sock") || len(s2.RootKeys("")) != 1 {
		t.Fatalf("forget: %+v", s2.RootKeys(""))
	}
}

func TestARootKeyNeedsUserVerification(t *testing.T) {
	s, _, _ := newTest(t)
	_, d := s.MintFor(HowTailnet, "Chrome on Android", "n1", "")
	k := softkey.New()
	k.NoUV = true
	if _, err := makeRootKey(s, d, k, PurposeRootKey); err == nil {
		t.Fatal("a key without user verification was kept")
	}
	if len(s.RootKeys("")) != 0 {
		t.Fatal("kept")
	}
}

// V0.root-run (0051 3): signing a client out drops its Run as root keys
// here, and tells who listens which ones went, so the front takes them out
// of every root helper it reaches. Another client's keys stay.
func TestSigningOutDropsTheClientsRootKeys(t *testing.T) {
	s, kv, c := newTest(t)
	d, _ := enrolled(t, s)
	rk, err := makeRootKey(s, d, softkey.New(), PurposeRootKey)
	if err != nil {
		t.Fatal(err)
	}
	var heard []string
	s.OnRevoke(func(g Gone) { heard = append(heard, g.RootKeys...) })
	s.Revoke(d.Client(), "owner.sock")
	if len(heard) != 1 || heard[0] != rk.ID {
		t.Fatalf("heard %v, want [%s]", heard, rk.ID)
	}
	if got := s.RootKeys(d.Client()); len(got) != 0 {
		t.Fatalf("kept %+v", got)
	}
	s2, err := Open(kv, c.now)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.RootKeys(""); len(got) != 0 {
		t.Fatalf("after a restart: %+v", got)
	}
}
