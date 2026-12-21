package session

// V0.root-key (decision 0051 3, slice 2): a client makes a passkey that may
// approve Run as root. The front keeps only its public half, so the owner
// can add it at the machine (fyr root key add, root's own proof) and so a
// later Run card knows which keys are this client's. Nothing here lets the
// key approve anything: only the root-owned helper's own list does.

import (
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/meros/fyr/internal/webauthn"
)

const (
	kvRootKeys = "auth.rootkeys"
	// PurposeRootKey is the challenge of making a Run as root key.
	PurposeRootKey = "root-key"
	maxRootKeys    = 10
)

// RootKey is the public half of a client's Run as root passkey, as the
// front keeps it. It is a separate credential from the client's unlock
// (0051 3), so removing one leaves the other.
type RootKey struct {
	ID     string `json:"id"`        // the credential id, base64url
	Key    string `json:"publicKey"` // the COSE public key, base64url
	RPID   string `json:"rpId"`
	Origin string `json:"origin"`
	Synced bool   `json:"synced,omitempty"`
	// Name is what the owner reads at the machine: the client and the
	// address it made the key at.
	Name    string `json:"name"`
	Client  string `json:"client"`
	Created string `json:"created"`
}

// ErrTooManyRootKeys: the client made as many root keys as it may keep.
var ErrTooManyRootKeys = errors.New("this device has as many Run as root keys as it may keep: remove one first")

func (s *Store) openRootKeys() error {
	s.rootKeys = map[string][]RootKey{}
	raw, err := s.kv.GetKV(kvRootKeys)
	if err != nil {
		return err
	}
	if raw != "" {
		if err := jsonUnmarshal(raw, &s.rootKeys); err != nil {
			return fmt.Errorf("%s: %w", kvRootKeys, err)
		}
	}
	if s.rootKeys == nil {
		s.rootKeys = map[string][]RootKey{}
	}
	return nil
}

// MakeRootKey keeps the Run as root passkey the session's client made with
// the challenge of purpose PurposeRootKey. origin and rpID are the front's,
// from the request. Any signed-in client may make one, a read-only one too:
// it changes only the client's own record, and the key approves nothing
// until the owner adds it at the machine.
func (s *Store) MakeRootKey(d *Device, origin, rpID string, c Credential) (RootKey, error) {
	client := d.Client()
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.takeChallengeLocked(d.Hash, PurposeRootKey)
	switch {
	case !ok:
		return RootKey{}, ErrChallenge
	case len(s.rootKeys[client]) >= maxRootKeys:
		return RootKey{}, ErrTooManyRootKeys
	}
	cred, err := webauthn.Register(unb64(c.AttestationObject), unb64(c.ClientDataJSON), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID})
	if err != nil {
		s.auditLocked("root-key-refused", "device:"+client, err.Error())
		return RootKey{}, err
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	for _, l := range s.rootKeys {
		for _, k := range l {
			if k.ID == id {
				return RootKey{}, errors.New("that passkey is already kept")
			}
		}
	}
	name := s.clientNameLocked(client)
	if len(name) > 50 {
		name = name[:50]
	}
	k := RootKey{
		ID: id, Key: base64.RawURLEncoding.EncodeToString(cred.Key), RPID: rpID, Origin: origin, Synced: cred.Synced,
		Name: name + " · " + rpID, Client: client, Created: s.now().UTC().Format("2006-01-02T15:04:05Z"),
	}
	if len(k.Name) > 80 {
		k.Name = k.Name[:80]
	}
	s.rootKeys[client] = append(s.rootKeys[client], k)
	s.saveJSON(kvRootKeys, s.rootKeys)
	synced := ""
	if k.Synced {
		synced = ", synced by the platform's account"
	}
	s.auditLocked("root-key-made", "device:"+client, fmt.Sprintf("%s for %s%s; it approves nothing until it is added at the machine", k.Name, rpID, synced))
	return k, nil
}

// RootKeys are the Run as root keys clients made, newest last; client ""
// is every client's.
func (s *Store) RootKeys(client string) []RootKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []RootKey
	for c, l := range s.rootKeys {
		if client == "" || c == client {
			out = append(out, l...)
		}
	}
	sortRootKeys(out)
	return out
}

func sortRootKeys(l []RootKey) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j].Created < l[j-1].Created; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

// ForgetRootKey drops the front's record of one root key (it does not
// touch the helper's list). by is for the audit trail.
func (s *Store) ForgetRootKey(id, by string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c, l := range s.rootKeys {
		for i, k := range l {
			if k.ID == id {
				s.rootKeys[c] = append(l[:i:i], l[i+1:]...)
				if len(s.rootKeys[c]) == 0 {
					delete(s.rootKeys, c)
				}
				s.saveJSON(kvRootKeys, s.rootKeys)
				s.auditLocked("root-key-forgotten", by, k.Name)
				return true
			}
		}
	}
	return false
}

// AuditRootPress writes down a Run as root press a read-only client sent
// with a passkey's answer while locked (V0.root-run): the one write it may.
func (s *Store) AuditRootPress(client, what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditLocked("root-press", "device:"+client, what)
}
