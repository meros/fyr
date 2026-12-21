// Package softkey is a platform authenticator in software, for tests: it
// answers navigator.credentials.create and get as a phone would, with an
// ES256 key, so the front's checks (internal/webauthn) run against the bytes
// a browser sends. It is never used outside tests.
package softkey

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"sort"
)

// Key is one passkey on one authenticator.
type Key struct {
	ID    []byte
	priv  *ecdsa.PrivateKey
	Count uint32
	// Step is how much the counter goes up per use; 0 keeps it at 0, as a
	// synced passkey does.
	Step uint32
	// NoUV answers without user verification; NoUP without the user present.
	NoUV, NoUP bool
	// Synced marks the key backed up (BE and BS).
	Synced bool
}

// New makes a key whose counter goes up by one per use.
func New() *Key {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := make([]byte, 16)
	rand.Read(id)
	return &Key{ID: id, priv: priv, Step: 1}
}

// Response is what a browser posts, base64url without padding, as the
// web client sends it.
type Response struct {
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AttestationObject string `json:"attestationObject,omitempty"`
	AuthenticatorData string `json:"authenticatorData,omitempty"`
	Signature         string `json:"signature,omitempty"`
}

var b64 = base64.RawURLEncoding

// ClientData is the clientDataJSON a browser makes.
func ClientData(typ string, challenge []byte, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": b64.EncodeToString(challenge), "origin": origin, "crossOrigin": false})
	return b
}

func (k *Key) flags(at bool) byte {
	var f byte
	if !k.NoUP {
		f |= 1
	}
	if !k.NoUV {
		f |= 4
	}
	if k.Synced {
		f |= 8 | 16
	}
	if at {
		f |= 64
	}
	return f
}

func (k *Key) authData(rpID string, at bool) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append([]byte{}, h[:]...)
	out = append(out, k.flags(at))
	out = binary.BigEndian.AppendUint32(out, k.Count)
	if at {
		out = append(out, make([]byte, 16)...) // AAGUID: zero, as with attestation none
		out = binary.BigEndian.AppendUint16(out, uint16(len(k.ID)))
		out = append(out, k.ID...)
		out = append(out, k.COSE()...)
	}
	return out
}

// COSE is the key's public half as a COSE_Key.
func (k *Key) COSE() []byte {
	pub, _ := k.priv.PublicKey.Bytes() // 0x04 || X || Y
	return Map(map[int64]any{1: int64(2), 3: int64(-7), -1: int64(1), -2: pub[1:33], -3: pub[33:65]})
}

// Create answers navigator.credentials.create.
func (k *Key) Create(challenge []byte, origin, rpID string) Response {
	cd := ClientData("webauthn.create", challenge, origin)
	att := Map(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": k.authData(rpID, true)})
	return Response{ID: b64.EncodeToString(k.ID), ClientDataJSON: b64.EncodeToString(cd), AttestationObject: b64.EncodeToString(att)}
}

// Get answers navigator.credentials.get; the counter goes up by Step first.
func (k *Key) Get(challenge []byte, origin, rpID string) Response {
	return k.GetWith(ClientData("webauthn.get", challenge, origin), rpID)
}

// GetWith is Get over a clientDataJSON the test made.
func (k *Key) GetWith(cd []byte, rpID string) Response {
	k.Count += k.Step
	ad := k.authData(rpID, false)
	sum := sha256.Sum256(cd)
	h := sha256.Sum256(append(append([]byte{}, ad...), sum[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, k.priv, h[:])
	return Response{ID: b64.EncodeToString(k.ID), ClientDataJSON: b64.EncodeToString(cd), AuthenticatorData: b64.EncodeToString(ad), Signature: b64.EncodeToString(sig)}
}

// Map encodes a map with int64 or string keys as CBOR. Values are int64,
// string, []byte, bool or a nested map of the same kinds.
func Map[K int64 | string](m map[K]any) []byte {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := head(5, uint64(len(m)))
	for _, k := range keys {
		out = append(out, Item(k)...)
		out = append(out, Item(m[k])...)
	}
	return out
}

// Item encodes one value as CBOR.
func Item(v any) []byte {
	switch x := v.(type) {
	case int64:
		if x < 0 {
			return head(1, uint64(-1-x))
		}
		return head(0, uint64(x))
	case string:
		return append(head(3, uint64(len(x))), x...)
	case []byte:
		return append(head(2, uint64(len(x))), x...)
	case bool:
		if x {
			return []byte{0xf5}
		}
		return []byte{0xf4}
	case map[string]any:
		return Map(x)
	case map[int64]any:
		return Map(x)
	}
	panic("softkey: cannot encode")
}

func head(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 1<<8:
		return []byte{major<<5 | 24, byte(n)}
	case n < 1<<16:
		return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(n))
	case n < 1<<32:
		return binary.BigEndian.AppendUint32([]byte{major<<5 | 26}, uint32(n))
	}
	return binary.BigEndian.AppendUint64([]byte{major<<5 | 27}, n)
}
