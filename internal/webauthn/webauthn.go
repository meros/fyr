// Package webauthn checks passkeys (decision 0042 4, V0.passkey-unlock): a
// registration when a client sets up its unlock, and an assertion each time
// it unlocks. It is the relying party's half of WebAuthn Level 2 and no more:
// user verification is always required, attestation is not asked for (its
// statement is ignored), and the keys are ES256, EdDSA or RS256.
//
// It is written by hand (0042's Consequences weighed a library): the checks
// are a few hashes and one signature, and the parsing is a small CBOR subset
// (cbor.go) and a COSE key (cose.go).
package webauthn

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

// Flags of the authenticator data (WebAuthn 6.1).
const (
	flagUP = 1 << 0 // user present
	flagUV = 1 << 2 // user verified
	flagBE = 1 << 3 // backup eligible: the key may be synced
	flagBS = 1 << 4 // backed up: the key is synced now
	flagAT = 1 << 6 // attested credential data follows
	flagED = 1 << 7 // extensions follow
)

// maxCredID is the longest credential id WebAuthn allows.
const maxCredID = 1023

// Expect is what the relying party wants a response to say.
type Expect struct {
	// Challenge is the one the front gave this session, raw bytes.
	Challenge []byte
	// Origin is the origin the front serves the request on, such as
	// https://phone.example.ts.net.
	Origin string
	// RPID is the relying party id: the origin's host name.
	RPID string
}

// Credential is a passkey as it is kept: its id, its public key as the COSE
// bytes the authenticator sent, and the sign counter.
type Credential struct {
	ID    []byte
	Key   []byte // COSE_Key
	Alg   int64
	Count uint32
	// Synced: the authenticator said the key is backed up (a passkey the
	// platform's account keeps on the owner's other devices).
	Synced bool
}

// Errors a caller tells apart.
var (
	// ErrCounter: the sign counter did not go up; the key may be cloned.
	ErrCounter = errors.New("webauthn: the sign counter went back")
	// ErrVerify: the response is well formed and does not prove what it must.
	ErrVerify = errors.New("webauthn: the passkey's answer does not verify")
)

func fail(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrVerify}, a...)...)
}

// clientData is what the browser signs over (WebAuthn 5.8.1).
type clientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

func checkClientData(raw []byte, typ string, want Expect) error {
	var c clientData
	if err := json.Unmarshal(raw, &c); err != nil {
		return fail("clientDataJSON: %v", err)
	}
	if c.Type != typ {
		return fail("type is %q, not %q", c.Type, typ)
	}
	got, err := base64.RawURLEncoding.DecodeString(c.Challenge)
	if err != nil || len(want.Challenge) == 0 || subtle.ConstantTimeCompare(got, want.Challenge) != 1 {
		return fail("the challenge is not the one given")
	}
	if c.Origin != want.Origin {
		return fail("origin %q, not %q", c.Origin, want.Origin)
	}
	if c.CrossOrigin {
		return fail("made in a cross-origin frame")
	}
	return nil
}

// authData is the authenticator data (WebAuthn 6.1).
type authData struct {
	rpIDHash []byte
	flags    byte
	count    uint32
	credID   []byte
	key      []byte // COSE_Key bytes, with attested credential data
}

func parseAuthData(b []byte, wantKey bool) (authData, error) {
	var a authData
	if len(b) < 37 {
		return a, fail("authenticator data is %d bytes", len(b))
	}
	a.rpIDHash, a.flags, a.count = b[:32], b[32], binary.BigEndian.Uint32(b[33:37])
	rest := b[37:]
	if a.flags&flagAT != 0 {
		if len(rest) < 18 {
			return a, fail("attested credential data is cut short")
		}
		n := int(binary.BigEndian.Uint16(rest[16:18]))
		rest = rest[18:]
		if n == 0 || n > maxCredID || len(rest) < n {
			return a, fail("credential id of %d bytes", n)
		}
		a.credID, rest = rest[:n], rest[n:]
		_, m, err := decodeCBOR(rest)
		if err != nil {
			return a, fail("credential public key: %v", err)
		}
		a.key, rest = rest[:m], rest[m:]
	}
	if wantKey != (a.key != nil) {
		return a, fail("attested credential data present: %v, wanted %v", a.key != nil, wantKey)
	}
	if a.flags&flagED != 0 {
		_, m, err := decodeCBOR(rest)
		if err != nil {
			return a, fail("extensions: %v", err)
		}
		rest = rest[m:]
	}
	if len(rest) != 0 {
		return a, fail("%d bytes after the authenticator data", len(rest))
	}
	return a, nil
}

func (a authData) check(rpID string) error {
	want := sha256.Sum256([]byte(rpID))
	if !bytes.Equal(a.rpIDHash, want[:]) {
		return fail("the RP ID is not %q", rpID)
	}
	if a.flags&flagUP == 0 {
		return fail("the user was not present")
	}
	if a.flags&flagUV == 0 {
		return fail("the user was not verified")
	}
	return nil
}

// Register checks the answer of navigator.credentials.create (WebAuthn 7.1)
// and returns the passkey to keep. attestationObject and clientDataJSON are
// the raw bytes of the response.
func Register(attestationObject, clientDataJSON []byte, want Expect) (Credential, error) {
	if err := checkClientData(clientDataJSON, "webauthn.create", want); err != nil {
		return Credential{}, err
	}
	v, n, err := decodeCBOR(attestationObject)
	if err != nil || n != len(attestationObject) {
		return Credential{}, fail("attestationObject is not one CBOR map")
	}
	m, _ := v.(map[any]any)
	raw, _ := m["authData"].([]byte)
	if _, ok := m["fmt"].(string); !ok || raw == nil {
		return Credential{}, fail("attestationObject has no fmt or authData")
	}
	// The attestation statement is not checked: none was asked for, and who
	// made the authenticator does not decide anything here.
	a, err := parseAuthData(raw, true)
	if err != nil {
		return Credential{}, err
	}
	if err := a.check(want.RPID); err != nil {
		return Credential{}, err
	}
	k, err := parseCOSE(a.key)
	if err != nil {
		return Credential{}, err
	}
	return Credential{ID: a.credID, Key: a.key, Alg: k.alg, Count: a.count, Synced: a.flags&flagBS != 0}, nil
}

// Assert checks the answer of navigator.credentials.get (WebAuthn 7.2) for
// the passkey c, and returns the counter to keep. ErrCounter says the counter
// did not go up: the caller refuses and writes it down. A counter that stays
// 0 on both sides is a synced passkey's, and is accepted.
func Assert(c Credential, clientDataJSON, authenticatorData, signature []byte, want Expect) (uint32, error) {
	if err := checkClientData(clientDataJSON, "webauthn.get", want); err != nil {
		return 0, err
	}
	a, err := parseAuthData(authenticatorData, false)
	if err != nil {
		return 0, err
	}
	if err := a.check(want.RPID); err != nil {
		return 0, err
	}
	k, err := parseCOSE(c.Key)
	if err != nil {
		return 0, err
	}
	sum := sha256.Sum256(clientDataJSON)
	signed := append(append([]byte(nil), authenticatorData...), sum[:]...)
	if !k.verify(signed, signature) {
		return 0, fail("the signature does not match the key")
	}
	if (a.count != 0 || c.Count != 0) && a.count <= c.Count {
		return 0, ErrCounter
	}
	return a.count, nil
}
