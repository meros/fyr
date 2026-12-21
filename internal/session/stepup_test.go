package session

import (
	"errors"
	"testing"
	"time"

	"github.com/meros/fyr/internal/webauthn/softkey"
)

const (
	pcOrigin = "https://laptop.example.ts.net"
	pcRP     = "laptop.example.ts.net"
)

// V0.passkey-step-up (0030 Amendment 2 (4)): a session's age no longer lets
// it change who is trusted; a passkey's confirmation does, for the step-up
// time, and only for that session.
func TestOnlyAPasskeyLetsASessionChangeWhoIsTrusted(t *testing.T) {
	s, _, c := newTest(t)
	s.SetStepUp(DefaultStepUp)
	_, d := s.MintFor(HowLink, "Firefox on Linux", "", "")
	c.t = c.t.Add(time.Hour)
	if err := s.StepUp(d.ID); !errors.Is(err, ErrNoKey) {
		t.Fatalf("an hour-old session with no passkey: %v", err)
	}
	// A link's session sets up no passkey by itself; the owner socket opens its window.
	k := softkey.New()
	enrol := func(d *Device) error {
		_, err := s.Enrol(d, pcOrigin, pcRP, "Firefox", cred(k.Create(s.Challenge(d.Hash, PurposeEnrol), pcOrigin, pcRP)))
		return err
	}
	if err := enrol(d); !errors.Is(err, ErrNoKeySetup) {
		t.Fatalf("a full client set up a passkey with no window: %v", err)
	}
	s.AllowEnrol(d.Client(), "owner.sock")
	if err := enrol(d); err != nil {
		t.Fatal(err)
	}
	if err := s.StepUp(d.ID); !errors.Is(err, ErrConfirm) {
		t.Fatalf("with a passkey, before confirming: %v", err)
	}
	confirm := func(d *Device, k *softkey.Key) (time.Time, error) {
		return s.Confirm(d, pcOrigin, pcRP, cred(k.Get(s.Challenge(d.Hash, PurposeConfirm), pcOrigin, pcRP)))
	}
	// The wrong key, and an unlock's challenge, confirm nothing.
	if _, err := confirm(d, softkey.New()); err == nil {
		t.Fatal("another key confirmed")
	}
	ch := s.Challenge(d.Hash, PurposeUnlock)
	if _, err := s.Confirm(d, pcOrigin, pcRP, cred(k.Get(ch, pcOrigin, pcRP))); !errors.Is(err, ErrChallenge) {
		t.Fatalf("an unlock's challenge: %v", err)
	}
	if _, err := confirm(d, k); err != nil {
		t.Fatal(err)
	}
	if err := s.StepUp(d.ID); err != nil {
		t.Fatalf("after confirming: %v", err)
	}
	// Another session of the same client is not confirmed by it.
	_, d2 := s.MintFor(HowLink, "Firefox on Linux", "", "")
	if err := s.StepUp(d2.ID); err == nil {
		t.Fatal("a confirmation carried to another session")
	}
	c.t = c.t.Add(DefaultStepUp)
	if err := s.StepUp(d.ID); !errors.Is(err, ErrConfirm) {
		t.Fatalf("after the step-up time: %v", err)
	}
	// A read-only client confirms nothing; switching ends a confirmation.
	confirm(d, k)
	s.SetReadOnly(d.Client(), true, "owner.sock")
	if err := s.StepUp(d.ID); err == nil {
		t.Fatal("a confirmation outlived the switch to read-only")
	}
	if _, err := confirm(d, k); !errors.Is(err, ErrIsReadOnly) {
		t.Fatalf("a read-only client confirmed: %v", err)
	}
	if found := func() bool {
		for _, a := range s.Audit() {
			if a.Event == "confirm" {
				return true
			}
		}
		return false
	}(); !found {
		t.Error("a confirmation is not in the audit trail")
	}
}

// The machine's own command: a session the owner socket made (fyr open) sets
// up its first passkey within 10 minutes, and a confirmed session sets up
// another, at another address.
func TestALocalSessionSetsUpItsFirstPasskey(t *testing.T) {
	s, _, c := newTest(t)
	s.SetStepUp(DefaultStepUp)
	_, d := s.Mint(HowLocal, "laptop")
	if s.EnrolOpen(d).IsZero() {
		t.Fatal("a fresh local session may not set up a passkey")
	}
	k := softkey.New()
	if _, err := s.Enrol(d, pcOrigin, pcRP, "Chrome", cred(k.Create(s.Challenge(d.Hash, PurposeEnrol), pcOrigin, pcRP))); err != nil {
		t.Fatal(err)
	}
	if !s.EnrolOpen(d).IsZero() {
		t.Fatal("a local session may set up a second passkey without confirming")
	}
	if _, err := s.Confirm(d, pcOrigin, pcRP, cred(k.Get(s.Challenge(d.Hash, PurposeConfirm), pcOrigin, pcRP))); err != nil {
		t.Fatal(err)
	}
	const rp2, o2 = "localhost", "http://localhost:7777"
	if _, err := s.Enrol(d, o2, rp2, "Chrome", cred(softkey.New().Create(s.Challenge(d.Hash, PurposeEnrol), o2, rp2))); err != nil {
		t.Fatalf("a confirmed session setting up a passkey at another address: %v", err)
	}
	// An old local session with no passkey has no window.
	_, old := s.Mint(HowLocal, "desktop")
	c.t = c.t.Add(EnrolFor)
	if !s.EnrolOpen(old).IsZero() {
		t.Fatal("a local session older than 10 minutes may set up its first passkey")
	}
}

// The desktop apps: the owner socket confirms a session it made, and no other.
func TestTheOwnerSocketConfirmsOnlyItsOwnSessions(t *testing.T) {
	s, _, c := newTest(t)
	s.SetStepUp(DefaultStepUp)
	app, d := s.Mint(HowLocal, "The Fyr app on macOS")
	c.t = c.t.Add(time.Hour)
	if err := s.StepUp(d.ID); !errors.Is(err, ErrNoKey) {
		t.Fatalf("before: %v", err)
	}
	if _, err := s.ConfirmLocal(app); err != nil {
		t.Fatal(err)
	}
	if err := s.StepUp(d.ID); err != nil {
		t.Fatalf("after the socket confirmed: %v", err)
	}
	c.t = c.t.Add(DefaultStepUp)
	if err := s.StepUp(d.ID); err == nil {
		t.Fatal("the socket's confirmation outlived the step-up time")
	}
	link, _ := s.MintFor(HowLink, "Chrome on Linux", "", "")
	for _, ck := range []string{"", "nope", link} {
		if _, err := s.ConfirmLocal(ck); !errors.Is(err, ErrNotTheMachines) {
			t.Errorf("ConfirmLocal(%q): %v", ck, err)
		}
	}
	s.SetReadOnly(d.Client(), true, "owner.sock")
	if _, err := s.ConfirmLocal(app); !errors.Is(err, ErrIsReadOnly) {
		t.Errorf("a read-only app session: %v", err)
	}
}
