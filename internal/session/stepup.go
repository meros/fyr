package session

// V0.passkey-step-up (decision 0030 Amendment 2 (4), the owner's answers of
// 2026-12-21): what changes who is trusted (adding, approving or allowing a
// device, pairing an install, the read-only switch, the unlock switches)
// needs a passkey or the owner socket. A session's age proves nothing about
// who holds the device now, so it no longer counts. A full client confirms
// with its own passkey, and the confirmation lasts the step-up time (5
// minutes) for that session. It sets up its first passkey within 10 minutes
// of a session the owner socket made (fyr open on the machine), or inside a
// window the owner socket or a confirmed full client opened for it.

import (
	"errors"
	"time"
)

// PurposeConfirm is a challenge for a full client's confirmation.
const PurposeConfirm = "confirm"

// Errors of the step-up, as the owner reads them.
var (
	ErrConfirm    = errors.New("this changes who is trusted: confirm it with this device's passkey, or run the command on the machine that runs Fyr (fyr device …, fyr pair)")
	ErrNoKey      = errors.New("this changes who is trusted and needs a passkey, which this device has none of: set one up in Settings → Sign-in, or run the command on the machine that runs Fyr (fyr device …, fyr pair)")
	ErrNoKeySetup = errors.New("setting up a passkey needs the machine that runs Fyr: run fyr open there and set it up within 10 minutes, or fyr device unlock-setup ID there")
	ErrIsReadOnly = errors.New("a read-only device changes no one's trust: a full device or the machine that runs Fyr can")
)

// confirmForLocked is how long a confirmation lasts.
func (s *Store) confirmForLocked() time.Duration {
	if s.stepUp > 0 {
		return s.stepUp
	}
	return DefaultStepUp
}

// Confirm checks a full client's passkey; the session may change who is
// trusted until the returned time. A failed try counts as a failed unlock does.
func (s *Store) Confirm(d *Device, origin, rpID string, c Credential) (time.Time, error) {
	client := d.Client()
	s.mu.Lock()
	if s.readOnly[client] {
		s.takeChallengeLocked(d.Hash, PurposeConfirm)
		s.mu.Unlock()
		return time.Time{}, ErrIsReadOnly
	}
	if err := s.assertLocked(d, PurposeConfirm, origin, rpID, c); err != nil {
		return time.Time{}, err // assertLocked let go of s.mu
	}
	until := s.now().Add(s.confirmForLocked())
	s.proofs[d.Hash] = &grant{client: client, until: until}
	s.auditLocked("confirm", "device:"+client, d.ID+" at "+rpID)
	s.mu.Unlock()
	return until, nil
}

// Confirmed is when the session's confirmation ends; the zero time when it has none.
func (s *Store) Confirmed(sessionHash string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.proofs[sessionHash]; g != nil && s.now().Before(g.until) {
		return g.until
	}
	return time.Time{}
}

// EnrolOpen is when the device's window to set up a passkey ends; the zero
// time when it has none. A read-only client has the window a full client or
// the owner socket opened. A full client has that too, and also: the 10
// minutes after the owner socket made its session, while it has no passkey;
// and its session's confirmation, to set one up at another address.
func (s *Store) EnrolOpen(d *Device) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.enrolOpenLocked(d); s.now().Before(u) {
		return u
	}
	return time.Time{}
}

func (s *Store) enrolOpenLocked(d *Device) time.Time {
	client := d.Client()
	until := s.enrol[client]
	if s.readOnly[client] {
		return until
	}
	later := func(t time.Time) {
		if t.After(until) {
			until = t
		}
	}
	if d.How == HowLocal && len(s.passkeys[client]) == 0 {
		later(d.Created.Add(EnrolFor))
	}
	if g := s.proofs[d.Hash]; g != nil {
		later(g.until)
	}
	return until
}

// StepUp checks that a session may change who is trusted now: a passkey
// confirmed it (Confirm) within the step-up time. ErrConfirm says the client
// has a passkey to confirm with; ErrNoKey that it has none. A zero step-up
// time turns the check off (a test's setting).
func (s *Store) StepUp(deviceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stepUp <= 0 {
		return nil
	}
	for _, d := range s.devices {
		if d.ID != deviceID || d.Pending {
			continue
		}
		if g := s.proofs[d.Hash]; g != nil && s.now().Before(g.until) {
			return nil
		}
		if len(s.passkeys[d.Client()]) > 0 {
			return ErrConfirm
		}
		return ErrNoKey
	}
	return ErrNoKey
}

// ErrNotTheMachines: the owner socket confirms only a session it made.
var ErrNotTheMachines = errors.New("the owner socket confirms only a session it made (fyr open, the desktop apps)")

// ConfirmLocal is the owner socket's confirmation of a session it made
// (HowLocal): the desktop apps on the laptop and the Mac, whose windows have
// no passkey to use, ask the machine's own socket instead (the owner's
// choice, V0.passkey-step-up). Whoever can open the socket is the owner, so
// it stands for the passkey: the session may change who is trusted for the
// step-up time.
func (s *Store) ConfirmLocal(cookie string) (time.Time, error) {
	if cookie == "" {
		return time.Time{}, ErrNotTheMachines
	}
	h := hash(cookie)
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[h]
	if d == nil || d.Pending || d.How != HowLocal {
		return time.Time{}, ErrNotTheMachines
	}
	if s.readOnly[d.Client()] {
		return time.Time{}, ErrIsReadOnly
	}
	until := s.now().Add(s.confirmForLocked())
	s.proofs[h] = &grant{client: d.Client(), until: until}
	s.auditLocked("confirm", "owner.sock", d.ID+" (the desktop app)")
	return until, nil
}
