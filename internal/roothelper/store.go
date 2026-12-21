package roothelper

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/webauthn"
)

// Key is a passkey the helper accepts (0051 3): its credential id, its
// public key, and the RP ID and origins it is valid for. The owner adds it
// at the machine with root's own proof; no Fyr page or session can.
type Key struct {
	ID        string    `json:"id"`        // credential id, base64url
	Name      string    `json:"name"`      // for the owner: which phone
	PublicKey string    `json:"publicKey"` // COSE_Key, base64url
	RPID      string    `json:"rpId"`
	Origins   []string  `json:"origins"`
	Synced    bool      `json:"synced,omitempty"`
	Added     time.Time `json:"added,omitzero"`
}

var b64 = base64.RawURLEncoding

// Check refuses a key the helper could not use.
func (k Key) Check() error {
	id, err := b64.DecodeString(k.ID)
	if err != nil || len(id) == 0 || len(id) > 1023 {
		return errors.New("the credential id is not base64url of 1 to 1023 bytes")
	}
	if k.Name == "" || len(k.Name) > 80 || strings.ContainsAny(k.Name, "\x00\n\r") {
		return errors.New("the key needs a name of one line, at most 80 bytes")
	}
	pub, err := b64.DecodeString(k.PublicKey)
	if err != nil {
		return errors.New("the public key is not base64url")
	}
	if _, err := webauthn.KeyAlg(pub); err != nil {
		return err
	}
	if k.RPID == "" || strings.ContainsAny(k.RPID, "/: ") {
		return fmt.Errorf("the RP ID %q is not a host name", k.RPID)
	}
	if len(k.Origins) == 0 {
		return errors.New("the key needs the origins it is valid for")
	}
	for _, o := range k.Origins {
		u, err := url.Parse(o)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
			return fmt.Errorf("the origin %q is not https://host[:port]", o)
		}
		if h := u.Hostname(); h != k.RPID && !strings.HasSuffix(h, "."+k.RPID) {
			return fmt.Errorf("the origin %q is not on the RP ID %q", o, k.RPID)
		}
	}
	return nil
}

// Fingerprint is a short name of the public key the owner compares with
// what the phone showed when it made the key.
func Fingerprint(publicKey string) string {
	pub, _ := b64.DecodeString(publicKey)
	s := sha256.Sum256(pub)
	h := hex.EncodeToString(s[:8])
	return h[0:4] + " " + h[4:8] + " " + h[8:12] + " " + h[12:16]
}

// Info is what the owner's user may see of the key.
func (k Key) Info(fixed bool) KeyInfo {
	return KeyInfo{ID: k.ID, Name: k.Name, RPID: k.RPID, Origins: k.Origins, Synced: k.Synced, Fixed: fixed, Added: k.Added, Fingerprint: Fingerprint(k.PublicKey)}
}

// state is the helper's file in its state folder, root's alone.
type state struct {
	Helper  string            `json:"helper"` // random id, hex
	Keys    []Key             `json:"keys"`
	Counts  map[string]uint32 `json:"counts,omitempty"`  // sign counters by credential id
	Removed []string          `json:"removed,omitempty"` // fixed keys the owner removed
}

// Store is the list of keys: the ones added at the machine (the state
// folder) and the ones in the system's configuration (Fixed, read only).
// Every change holds an exclusive lock on the folder, since each connection
// is its own process (Accept=yes).
type Store struct {
	Dir   string // e.g. /var/lib/fyr-root, mode 0700
	Fixed string // e.g. /etc/fyr-root/keys.json; may not exist
	// Warn hears of a key in Fixed that is skipped; nil drops it.
	Warn func(format string, a ...any)
}

func (s Store) path() string { return filepath.Join(s.Dir, "state.json") }

// locked runs f with the folder locked and the state read; f returns
// whether to write the state back.
func (s Store) locked(f func(st *state) (bool, error)) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	lf, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	var st state
	b, err := os.ReadFile(s.path())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(b, &st); err != nil {
			return fmt.Errorf("%s: %v", s.path(), err)
		}
	}
	write := false
	if st.Helper == "" {
		id := make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			return err
		}
		st.Helper, write = hex.EncodeToString(id), true
	}
	w, err := f(&st)
	if err != nil {
		return err
	}
	if !w && !write {
		return nil
	}
	out, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

func (s Store) fixed() ([]Key, error) {
	if s.Fixed == "" {
		return nil, nil
	}
	b, err := os.ReadFile(s.Fixed)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Keys []Key `json:"keys"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %v", s.Fixed, err)
	}
	return f.Keys, nil
}

// entry is a key with where it came from.
type entry struct {
	Key
	fixed bool
}

// all is every key in force: the added ones, then the fixed ones the owner
// has not removed. A fixed key that fails Check is skipped.
func (s Store) all(st *state) ([]entry, error) {
	fx, err := s.fixed()
	if err != nil {
		return nil, err
	}
	var out []entry
	seen := map[string]bool{}
	for _, k := range st.Keys {
		out, seen[k.ID] = append(out, entry{k, false}), true
	}
	for _, k := range fx {
		if seen[k.ID] || contains(st.Removed, k.ID) {
			continue
		}
		if err := k.Check(); err != nil {
			if s.Warn != nil {
				s.Warn("%s: key %q is skipped: %v", s.Fixed, k.Name, err)
			}
			continue
		}
		out, seen[k.ID] = append(out, entry{k, true}), true
	}
	return out, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// HelperID is the helper's random id, made at its first start.
func (s Store) HelperID() (string, error) {
	var id string
	err := s.locked(func(st *state) (bool, error) { id = st.Helper; return false, nil })
	return id, err
}

// List is every key in force.
func (s Store) List() ([]KeyInfo, error) {
	var out []KeyInfo
	err := s.locked(func(st *state) (bool, error) {
		es, err := s.all(st)
		for _, e := range es {
			out = append(out, e.Info(e.fixed))
		}
		return false, err
	})
	return out, err
}

// Add adds a key; only root calls it (cmd/fyr-root key add).
func (s Store) Add(k Key, now time.Time) error {
	if err := k.Check(); err != nil {
		return err
	}
	return s.locked(func(st *state) (bool, error) {
		es, err := s.all(st)
		if err != nil {
			return false, err
		}
		for _, e := range es {
			if e.ID == k.ID {
				return false, fmt.Errorf("a key with this credential id is already added (%s)", e.Name)
			}
		}
		k.Added = now.UTC().Truncate(time.Second)
		st.Keys = append(st.Keys, k)
		st.Removed = remove(st.Removed, k.ID)
		return true, nil
	})
}

// Remove takes a key out of force by its credential id or its name: the
// owner's user may (0051 3). A fixed key stays in the configuration and is
// marked removed here.
func (s Store) Remove(idOrName string) (KeyInfo, error) {
	var gone KeyInfo
	err := s.locked(func(st *state) (bool, error) {
		es, err := s.all(st)
		if err != nil {
			return false, err
		}
		var hit []entry
		for _, e := range es {
			if e.ID == idOrName || e.Name == idOrName {
				hit = append(hit, e)
			}
		}
		switch len(hit) {
		case 0:
			return false, fmt.Errorf("no key %q", idOrName)
		case 1:
		default:
			return false, fmt.Errorf("%d keys are named %q; remove one by its id", len(hit), idOrName)
		}
		e := hit[0]
		gone = e.Info(e.fixed)
		if e.fixed {
			st.Removed = append(st.Removed, e.ID)
		} else {
			keep := st.Keys[:0]
			for _, k := range st.Keys {
				if k.ID != e.ID {
					keep = append(keep, k)
				}
			}
			st.Keys = keep
		}
		delete(st.Counts, e.ID)
		return true, nil
	})
	return gone, err
}

func remove(l []string, s string) []string {
	out := l[:0]
	for _, x := range l {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

// verify checks an assertion against the keys in force, under the lock, and
// keeps the new sign counter before it returns: the script runs only after
// the counter is written. It returns the key that signed.
func (s Store) verify(a Assertion, chal []byte) (KeyInfo, error) {
	var who KeyInfo
	err := s.locked(func(st *state) (bool, error) {
		es, err := s.all(st)
		if err != nil {
			return false, err
		}
		var k *entry
		for i := range es {
			if es[i].ID == a.ID {
				k = &es[i]
			}
		}
		if k == nil {
			return false, errors.New("the passkey is not one of this helper's keys")
		}
		who = k.Info(k.fixed)
		cd, err1 := b64.DecodeString(a.ClientDataJSON)
		ad, err2 := b64.DecodeString(a.AuthenticatorData)
		sig, err3 := b64.DecodeString(a.Signature)
		pub, err4 := b64.DecodeString(k.PublicKey)
		id, err5 := b64.DecodeString(k.ID)
		if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
			return false, errors.New("the assertion is not base64url")
		}
		// The origin is one the key was added for; webauthn.Assert then
		// checks it is the one the browser signed.
		var c struct {
			Origin string `json:"origin"`
		}
		if json.Unmarshal(cd, &c) != nil || !contains(k.Origins, c.Origin) {
			return false, fmt.Errorf("the origin %q is not one this key was added for", c.Origin)
		}
		alg, err := webauthn.KeyAlg(pub)
		if err != nil {
			return false, err
		}
		cred := webauthn.Credential{ID: id, Key: pub, Alg: alg, Count: st.Counts[k.ID]}
		n, err := webauthn.Assert(cred, cd, ad, sig, webauthn.Expect{Challenge: chal, Origin: c.Origin, RPID: k.RPID})
		if err != nil {
			return false, err
		}
		if st.Counts == nil {
			st.Counts = map[string]uint32{}
		}
		st.Counts[k.ID] = n
		return true, nil
	})
	return who, err
}
