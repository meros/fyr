package session

// V0.passkey-unlock (decision 0042 4, 5; slice 2): a read-only client unlocks
// writes for 5 minutes with a passkey. The passkey is the client's, so every
// session of a phone unlocks with it; the grant is the session's, in memory,
// and never slides. Enrolling one needs a window that a full client or the
// owner socket opened for that client (rule 4): a read-only client can never
// give itself a way to write (rule 5).

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/meros/fyr/internal/webauthn"
)

const (
	kvPasskeys = "auth.passkeys"

	// UnlockFor is how long one unlock lets a read-only client write.
	UnlockFor = 5 * time.Minute
	// EnrolFor is how long a read-only client may set up its unlock after a
	// full client or the owner socket allowed it.
	EnrolFor     = 10 * time.Minute
	challengeTTL = 60 * time.Second
	maxFails     = 5                // failed unlocks ...
	failWindow   = 10 * time.Minute // ... within this time
	blockFor     = 10 * time.Minute // lock the client's unlock this long
	maxPasskeys  = 10               // per client: one per name it reaches Fyr by, and some to spare
)

// Passkey is a client's unlock key, as the front keeps it. Its public key is
// public; nothing here is a secret.
type Passkey struct {
	ID      string    `json:"id"`  // the credential id, base64url
	Key     []byte    `json:"key"` // the COSE public key
	Alg     int64     `json:"alg"`
	Count   uint32    `json:"count"`
	RPID    string    `json:"rpId"`
	Synced  bool      `json:"synced,omitempty"`
	Name    string    `json:"name,omitempty"` // the browser that made it
	Created time.Time `json:"created"`
	Used    time.Time `json:"used,omitzero"`
}

// Purposes of a challenge: one made for create is never good for get.
const (
	PurposeEnrol  = "enrol"
	PurposeUnlock = "unlock"
)

type challenge struct {
	b       []byte
	purpose string
	until   time.Time
}

type grant struct {
	client string
	until  time.Time
	timer  *time.Timer
}

// Errors of the unlock, as the owner reads them.
var (
	ErrNotReadOnly  = errors.New("this device is not read-only: it needs no unlock")
	ErrNoEnrol      = errors.New("setting up an unlock needs a full device's allow: switch this device to read-only from a full device, press Allow unlock setup on its row in Settings → Sign-in, or run fyr device unlock-setup on the machine that runs Fyr")
	ErrChallenge    = errors.New("the passkey's request ended: try again")
	ErrNoPasskey    = errors.New("no unlock is set up for this device at this address")
	ErrUnlockLocked = errors.New("too many failed passkey tries: this device's passkey is locked for 10 minutes")
	ErrTooMany      = errors.New("this device has as many passkeys as it may keep: remove one first")
)

func (s *Store) openPasskeys() error {
	s.passkeys = map[string][]Passkey{}
	if raw, err := s.kv.GetKV(kvPasskeys); err != nil {
		return err
	} else if raw != "" {
		if err := jsonUnmarshal(raw, &s.passkeys); err != nil {
			return fmt.Errorf("%s: %w", kvPasskeys, err)
		}
	}
	if s.passkeys == nil {
		s.passkeys = map[string][]Passkey{}
	}
	s.enrol, s.challenges, s.grants, s.proofs, s.fails, s.blocked = map[string]time.Time{}, map[string]challenge{}, map[string]*grant{}, map[string]*grant{}, map[string][]time.Time{}, map[string]time.Time{}
	return nil
}

// Challenge gives the session of hash 32 random bytes for one passkey
// ceremony of purpose, good once, for 60 s. A newer one replaces it.
func (s *Store) Challenge(sessionHash, purpose string) []byte {
	b := make([]byte, 32)
	rand.Read(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for h, c := range s.challenges {
		if now.After(c.until) {
			delete(s.challenges, h)
		}
	}
	s.challenges[sessionHash] = challenge{b: b, purpose: purpose, until: now.Add(challengeTTL)}
	return b
}

// takeChallengeLocked uses up the session's challenge.
func (s *Store) takeChallengeLocked(sessionHash, purpose string) ([]byte, bool) {
	c, ok := s.challenges[sessionHash]
	delete(s.challenges, sessionHash)
	if !ok || c.purpose != purpose || s.now().After(c.until) {
		return nil, false
	}
	return c.b, true
}

// AllowEnrol opens the window in which the client may set up its unlock. by
// is "owner.sock", "device:<id>" or "roster", for the audit trail.
func (s *Store) AllowEnrol(client, by string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowEnrolLocked(client, by)
}

func (s *Store) allowEnrolLocked(client, by string) time.Time {
	until := s.now().Add(EnrolFor)
	s.enrol[client] = until
	s.auditLocked("unlock-setup-allowed", by, client+" ("+s.clientNameLocked(client)+")")
	return until
}

// EnrolUntil is when the client's window to set up its unlock ends; the zero
// time when it has none.
func (s *Store) EnrolUntil(client string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.enrol[client]; s.now().Before(u) {
		return u
	}
	return time.Time{}
}

// Credential is a passkey's answer as the web client posts it: base64url
// without padding.
type Credential struct {
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AttestationObject string `json:"attestationObject,omitempty"`
	AuthenticatorData string `json:"authenticatorData,omitempty"`
	Signature         string `json:"signature,omitempty"`
}

func unb64(s string) []byte {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil
	}
	return b
}

// Enrol keeps the passkey a read-only client made inside its window. origin
// and rpID are the front's, from the request; agent names the browser.
func (s *Store) Enrol(d *Device, origin, rpID, agent string, c Credential) (Passkey, error) {
	client := d.Client()
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.takeChallengeLocked(d.Hash, PurposeEnrol)
	switch {
	case !s.now().Before(s.enrolOpenLocked(d)):
		s.auditLocked("unlock-setup-refused", "device:"+client, "no window open")
		if !s.readOnly[client] {
			return Passkey{}, ErrNoKeySetup
		}
		return Passkey{}, ErrNoEnrol
	case !ok:
		return Passkey{}, ErrChallenge
	case len(s.passkeys[client]) >= maxPasskeys:
		return Passkey{}, ErrTooMany
	}
	cred, err := webauthn.Register(unb64(c.AttestationObject), unb64(c.ClientDataJSON), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID})
	if err != nil {
		s.auditLocked("unlock-setup-refused", "device:"+client, err.Error())
		return Passkey{}, err
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	for _, l := range s.passkeys {
		for _, p := range l {
			if p.ID == id {
				return Passkey{}, errors.New("that passkey is already set up")
			}
		}
	}
	p := Passkey{ID: id, Key: cred.Key, Alg: cred.Alg, Count: cred.Count, RPID: rpID, Synced: cred.Synced, Name: agent, Created: s.now()}
	s.passkeys[client] = append(s.passkeys[client], p)
	delete(s.enrol, client) // one passkey per allow
	s.saveJSON(kvPasskeys, s.passkeys)
	synced := ""
	if p.Synced {
		synced = ", synced by the platform's account"
	}
	s.auditLocked("unlock-setup", "device:"+client, fmt.Sprintf("%s (%s) for %s%s", client, s.clientNameLocked(client), rpID, synced))
	return p, nil
}

// UnlockIDs are the credential ids the client may unlock with at rpID.
func (s *Store) UnlockIDs(client, rpID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, p := range s.passkeys[client] {
		if p.RPID == rpID {
			out = append(out, p.ID)
		}
	}
	return out
}

// Passkeys lists a client's passkeys.
func (s *Store) Passkeys(client string) []Passkey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Passkey{}, s.passkeys[client]...)
}

// Unlock checks a read-only client's passkey and lets the session write for
// UnlockFor. A failed try counts; five in 10 minutes lock the client's
// unlock for 10 minutes, and OnUnlockLocked is told.
func (s *Store) Unlock(d *Device, origin, rpID string, c Credential) (time.Time, error) {
	client := d.Client()
	s.mu.Lock()
	if !s.readOnly[client] {
		s.takeChallengeLocked(d.Hash, PurposeUnlock)
		s.mu.Unlock()
		return time.Time{}, ErrNotReadOnly
	}
	if err := s.assertLocked(d, PurposeUnlock, origin, rpID, c); err != nil {
		return time.Time{}, err // assertLocked let go of s.mu
	}
	now := s.now()
	until := now.Add(UnlockFor)
	s.endGrantLocked(d.Hash)
	g := &grant{client: client, until: until}
	g.timer = time.AfterFunc(UnlockFor, func() { s.expire(d.Hash, g) })
	s.grants[d.Hash] = g
	s.auditLocked("unlock", "device:"+client, fmt.Sprintf("%s for 5 minutes, at %s", d.ID, rpID))
	s.mu.Unlock()
	return until, nil
}

// assertLocked checks c against the client's passkeys at rpID, for the
// session's challenge of purpose. On success it keeps the new sign counter
// and returns nil, s.mu still held. On failure it counts the try (five in 10
// minutes lock the client's passkey for 10 minutes), lets go of s.mu, tells
// OnUnlockLocked when the try locked it, and returns the error.
func (s *Store) assertLocked(d *Device, purpose, origin, rpID string, c Credential) error {
	client := d.Client()
	now := s.now()
	ch, ok := s.takeChallengeLocked(d.Hash, purpose)
	if now.Before(s.blocked[client]) {
		s.mu.Unlock()
		return ErrUnlockLocked
	}
	if !ok {
		s.mu.Unlock()
		return ErrChallenge
	}
	idx := -1
	for i, p := range s.passkeys[client] {
		if p.ID == c.ID && p.RPID == rpID {
			idx = i
		}
	}
	var err error
	var count uint32
	if idx < 0 {
		err = ErrNoPasskey
	} else {
		p := s.passkeys[client][idx]
		count, err = webauthn.Assert(webauthn.Credential{Key: p.Key, Alg: p.Alg, Count: p.Count}, unb64(c.ClientDataJSON), unb64(c.AuthenticatorData), unb64(c.Signature), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID})
	}
	if err != nil {
		ev := purpose + "-refused"
		if errors.Is(err, webauthn.ErrCounter) {
			ev = purpose + "-counter" // the key may be cloned
		}
		s.auditLocked(ev, "device:"+client, d.ID+": "+err.Error())
		locked := s.failLocked(client, now)
		fs := append([]func(ClientRef){}, s.onUnlockLocked...)
		ref := ClientRef{ID: client, Name: s.clientNameLocked(client), How: d.How}
		s.mu.Unlock()
		if locked {
			for _, f := range fs {
				f(ref)
			}
			return ErrUnlockLocked
		}
		return err
	}
	p := &s.passkeys[client][idx]
	p.Count, p.Used = count, now
	s.saveJSON(kvPasskeys, s.passkeys)
	delete(s.fails, client)
	return nil
}

// failLocked counts a failed unlock; true when it locks the client's unlock.
func (s *Store) failLocked(client string, now time.Time) bool {
	keep := s.fails[client][:0]
	for _, t := range s.fails[client] {
		if now.Sub(t) < failWindow {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	s.fails[client] = keep
	if len(keep) < maxFails {
		return false
	}
	delete(s.fails, client)
	s.blocked[client] = now.Add(blockFor)
	s.auditLocked("unlock-locked", "auto", client+" ("+s.clientNameLocked(client)+"): five failed unlocks in 10 minutes")
	return true
}

// Unlocked is when the session's unlock ends, and whether it is unlocked now.
func (s *Store) Unlocked(sessionHash string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.grants[sessionHash]
	if g == nil || !s.now().Before(g.until) || !s.readOnly[g.client] {
		return time.Time{}, false
	}
	return g.until, true
}

// Lock ends the session's unlock now (the owner's tap on the lock mark).
func (s *Store) Lock(d *Device) bool {
	s.mu.Lock()
	ok := s.grants[d.Hash] != nil
	if ok {
		s.endGrantLocked(d.Hash)
		s.auditLocked("lock", "device:"+d.Client(), d.ID)
	}
	fs := append([]func(string){}, s.onLock...)
	s.mu.Unlock()
	if ok {
		for _, f := range fs {
			f(d.Client())
		}
	}
	return ok
}

func (s *Store) expire(hash string, g *grant) {
	s.mu.Lock()
	if s.grants[hash] != g {
		s.mu.Unlock()
		return
	}
	delete(s.grants, hash)
	fs := append([]func(string){}, s.onLock...)
	s.mu.Unlock()
	for _, f := range fs {
		f(g.client)
	}
}

func (s *Store) endGrantLocked(hash string) {
	if g := s.grants[hash]; g != nil {
		g.timer.Stop()
		delete(s.grants, hash)
	}
}

// endClientGrantsLocked ends every unlock of the client's sessions and closes
// its window: the switch changed, or it was signed out.
func (s *Store) endClientGrantsLocked(client string) bool {
	ended := false
	for h, g := range s.grants {
		if g.client == client {
			s.endGrantLocked(h)
			ended = true
		}
	}
	for h, g := range s.proofs {
		if g.client == client {
			delete(s.proofs, h)
		}
	}
	delete(s.enrol, client)
	return ended
}

// OnLock is told of a client whose session's unlock ended (Lock, its 5
// minutes, a switch, a sign-out), so its forwards and streams end.
func (s *Store) OnLock(f func(client string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onLock = append(s.onLock, f)
}

// OnUnlockLocked is told when failed unlocks lock a client's unlock.
func (s *Store) OnUnlockLocked(f func(c ClientRef)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onUnlockLocked = append(s.onUnlockLocked, f)
}

// RemovePasskeys drops a client's passkeys: it can unlock no more until it
// sets one up again. by is for the audit trail.
func (s *Store) RemovePasskeys(id, by string) (ClientRef, error) {
	remote := s.remotes()
	s.mu.Lock()
	c, ok := s.clientRefLocked(id)
	if !ok {
		for _, r := range remote {
			if r.ID == id {
				c, ok = r.ClientRef, true
			}
		}
	}
	if !ok {
		s.mu.Unlock()
		return ClientRef{}, ErrNoClient
	}
	n := len(s.passkeys[c.ID])
	delete(s.passkeys, c.ID)
	s.saveJSON(kvPasskeys, s.passkeys)
	ended := s.endClientGrantsLocked(c.ID)
	if n > 0 {
		s.auditLocked("unlock-removed", by, c.ID+" ("+c.Name+")")
	}
	fs := append([]func(string){}, s.onLock...)
	s.mu.Unlock()
	if ended {
		for _, f := range fs {
			f(c.ID)
		}
	}
	return c, nil
}

// AuditWrite writes down a write an unlocked client made (0042 4: every
// write in the window is audited with the device).
func (s *Store) AuditWrite(client, what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditLocked("unlocked-write", "device:"+client, what)
}

// passkeyNamesLocked lists, sorted, the addresses a client unlocks at.
func (s *Store) passkeyNamesLocked(client string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range s.passkeys[client] {
		if !seen[p.RPID] {
			seen[p.RPID] = true
			out = append(out, p.RPID)
		}
	}
	sort.Strings(out)
	return out
}
