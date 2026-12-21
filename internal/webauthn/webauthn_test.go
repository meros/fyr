package webauthn_test

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/big"
	"testing"

	"github.com/meros/fyr/internal/webauthn"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

const (
	origin = "https://phone.example.ts.net"
	rpID   = "phone.example.ts.net"
)

func dec(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func challenge() []byte {
	b := make([]byte, 32)
	rand.Read(b)
	return b
}

func register(t *testing.T, k *softkey.Key) webauthn.Credential {
	t.Helper()
	ch := challenge()
	r := k.Create(ch, origin, rpID)
	c, err := webauthn.Register(dec(t, r.AttestationObject), dec(t, r.ClientDataJSON), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

func assert(t *testing.T, c webauthn.Credential, r softkey.Response, ch []byte, want webauthn.Expect) (uint32, error) {
	t.Helper()
	want.Challenge = ch
	return webauthn.Assert(c, dec(t, r.ClientDataJSON), dec(t, r.AuthenticatorData), dec(t, r.Signature), want)
}

var good = webauthn.Expect{Origin: origin, RPID: rpID}

func TestAPasskeyRegistersAndUnlocks(t *testing.T) {
	k := softkey.New()
	c := register(t, k)
	if string(c.ID) != string(k.ID) || c.Alg != webauthn.AlgES256 || c.Count != 0 || c.Synced {
		t.Fatalf("credential = %+v", c)
	}
	for i := uint32(1); i <= 3; i++ {
		ch := challenge()
		n, err := assert(t, c, k.Get(ch, origin, rpID), ch, good)
		if err != nil || n != i {
			t.Fatalf("use %d: count %d, %v", i, n, err)
		}
		c.Count = n
	}
}

func TestASyncedPasskeyKeepsItsCounterAtZero(t *testing.T) {
	k := softkey.New()
	k.Step, k.Synced = 0, true
	c := register(t, k)
	if !c.Synced {
		t.Fatal("a backed-up key is not marked synced")
	}
	for range 2 {
		ch := challenge()
		if n, err := assert(t, c, k.Get(ch, origin, rpID), ch, good); err != nil || n != 0 {
			t.Fatalf("count %d, %v", n, err)
		}
	}
}

func TestAnAssertionThatProvesTheWrongThingIsRefused(t *testing.T) {
	k := softkey.New()
	c := register(t, k)
	other := softkey.New()
	cases := map[string]func() error{
		"another challenge": func() error {
			_, err := assert(t, c, k.Get(challenge(), origin, rpID), challenge(), good)
			return err
		},
		"another origin": func() error {
			ch := challenge()
			_, err := assert(t, c, k.Get(ch, "https://evil.example", rpID), ch, good)
			return err
		},
		"another RP ID": func() error {
			ch := challenge()
			_, err := assert(t, c, k.Get(ch, origin, "example.ts.net"), ch, good)
			return err
		},
		"a create answer": func() error {
			ch := challenge()
			_, err := assert(t, c, k.GetWith(softkey.ClientData("webauthn.create", ch, origin), rpID), ch, good)
			return err
		},
		"another key": func() error {
			ch := challenge()
			_, err := assert(t, c, other.Get(ch, origin, rpID), ch, good)
			return err
		},
		"no user verification": func() error {
			k.NoUV = true
			defer func() { k.NoUV = false }()
			ch := challenge()
			_, err := assert(t, c, k.Get(ch, origin, rpID), ch, good)
			return err
		},
		"no user present": func() error {
			k.NoUP = true
			defer func() { k.NoUP = false }()
			ch := challenge()
			_, err := assert(t, c, k.Get(ch, origin, rpID), ch, good)
			return err
		},
		"a changed authenticator data": func() error {
			ch := challenge()
			r := k.Get(ch, origin, rpID)
			ad := dec(t, r.AuthenticatorData)
			ad[36] ^= 1 // the counter, after it was signed
			_, err := webauthn.Assert(c, dec(t, r.ClientDataJSON), ad, dec(t, r.Signature), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID})
			return err
		},
		"no challenge expected": func() error {
			r := k.Get(nil, origin, rpID)
			_, err := webauthn.Assert(c, dec(t, r.ClientDataJSON), dec(t, r.AuthenticatorData), dec(t, r.Signature), good)
			return err
		},
	}
	for name, f := range cases {
		if err := f(); !errors.Is(err, webauthn.ErrVerify) {
			t.Errorf("%s: err = %v, want ErrVerify", name, err)
		}
	}
}

func TestACounterThatGoesBackIsRefused(t *testing.T) {
	k := softkey.New()
	c := register(t, k)
	c.Count = 10
	ch := challenge()
	if _, err := assert(t, c, k.Get(ch, origin, rpID), ch, good); !errors.Is(err, webauthn.ErrCounter) {
		t.Fatalf("err = %v, want ErrCounter", err)
	}
	k.Count = 9 // the next use says 10: equal is not up
	ch = challenge()
	if _, err := assert(t, c, k.Get(ch, origin, rpID), ch, good); !errors.Is(err, webauthn.ErrCounter) {
		t.Fatalf("equal: err = %v, want ErrCounter", err)
	}
}

func TestARegistrationThatProvesTheWrongThingIsRefused(t *testing.T) {
	k := softkey.New()
	ch := challenge()
	try := func(r softkey.Response, want webauthn.Expect) error {
		_, err := webauthn.Register(dec(t, r.AttestationObject), dec(t, r.ClientDataJSON), want)
		return err
	}
	want := webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID}
	if err := try(k.Create(challenge(), origin, rpID), want); !errors.Is(err, webauthn.ErrVerify) {
		t.Errorf("another challenge: %v", err)
	}
	if err := try(k.Create(ch, origin, "example.ts.net"), want); !errors.Is(err, webauthn.ErrVerify) {
		t.Errorf("another RP ID: %v", err)
	}
	if err := try(k.Create(ch, "http://phone.example.ts.net", rpID), want); !errors.Is(err, webauthn.ErrVerify) {
		t.Errorf("another origin: %v", err)
	}
	k.NoUV = true
	if err := try(k.Create(ch, origin, rpID), want); !errors.Is(err, webauthn.ErrVerify) {
		t.Errorf("no user verification: %v", err)
	}
	k.NoUV = false
	get := k.Get(ch, origin, rpID) // an assertion's data has no key in it
	bad := softkey.Map(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": dec(t, get.AuthenticatorData)})
	if _, err := webauthn.Register(bad, softkey.ClientData("webauthn.create", ch, origin), want); !errors.Is(err, webauthn.ErrVerify) {
		t.Errorf("no attested credential data: %v", err)
	}
	if _, err := webauthn.Register([]byte{0xbf, 0xff}, softkey.ClientData("webauthn.create", ch, origin), want); err == nil {
		t.Error("an indefinite map was taken")
	}
}

// authData builds authenticator data for a key the test signs with itself.
func authData(flags byte, count uint32, credID, cose []byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append(append([]byte{}, h[:]...), flags)
	out = binary.BigEndian.AppendUint32(out, count)
	if cose != nil {
		out = append(out, make([]byte, 16)...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(credID)))
		out = append(append(out, credID...), cose...)
	}
	return out
}

func TestEdDSAAndRS256KeysVerify(t *testing.T) {
	edPub, edPriv, _ := ed25519.GenerateKey(rand.Reader)
	rsaPriv, _ := rsa.GenerateKey(rand.Reader, 2048)
	keys := map[string]struct {
		cose []byte
		sign func([]byte) []byte
	}{
		"EdDSA": {softkey.Map(map[int64]any{1: int64(1), 3: int64(-8), -1: int64(6), -2: []byte(edPub)}), func(m []byte) []byte { return ed25519.Sign(edPriv, m) }},
		"RS256": {softkey.Map(map[int64]any{1: int64(3), 3: int64(-257), -1: rsaPriv.N.Bytes(), -2: big.NewInt(int64(rsaPriv.E)).Bytes()}), func(m []byte) []byte {
			h := sha256.Sum256(m)
			s, _ := rsa.SignPKCS1v15(rand.Reader, rsaPriv, crypto.SHA256, h[:])
			return s
		}},
	}
	for name, k := range keys {
		ch := challenge()
		att := softkey.Map(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData(0x45, 0, []byte("cred"), k.cose)})
		c, err := webauthn.Register(att, softkey.ClientData("webauthn.create", ch, origin), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID})
		if err != nil {
			t.Fatalf("%s: Register: %v", name, err)
		}
		ch = challenge()
		cd := softkey.ClientData("webauthn.get", ch, origin)
		ad := authData(0x05, 7, nil, nil)
		sum := sha256.Sum256(cd)
		sig := k.sign(append(append([]byte{}, ad...), sum[:]...))
		if n, err := webauthn.Assert(c, cd, ad, sig, webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID}); err != nil || n != 7 {
			t.Fatalf("%s: Assert: %d, %v", name, n, err)
		}
		sig[0] ^= 1
		if _, err := webauthn.Assert(c, cd, ad, sig, webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID}); !errors.Is(err, webauthn.ErrVerify) {
			t.Fatalf("%s: a bad signature: %v", name, err)
		}
	}
}

func TestAWeakOrUnknownKeyIsRefused(t *testing.T) {
	small, _ := rsa.GenerateKey(rand.Reader, 1024)
	for name, cose := range map[string][]byte{
		"RSA 1024":        softkey.Map(map[int64]any{1: int64(3), 3: int64(-257), -1: small.N.Bytes(), -2: big.NewInt(65537).Bytes()}),
		"P-384":           softkey.Map(map[int64]any{1: int64(2), 3: int64(-35), -1: int64(2), -2: make([]byte, 48), -3: make([]byte, 48)}),
		"off the curve":   softkey.Map(map[int64]any{1: int64(2), 3: int64(-7), -1: int64(1), -2: make([]byte, 32), -3: make([]byte, 32)}),
		"no algorithm":    softkey.Map(map[int64]any{1: int64(2), -1: int64(1)}),
		"ES256 on Ed key": softkey.Map(map[int64]any{1: int64(1), 3: int64(-7), -1: int64(6), -2: make([]byte, 32)}),
	} {
		ch := challenge()
		att := softkey.Map(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData(0x45, 0, []byte("cred"), cose)})
		if _, err := webauthn.Register(att, softkey.ClientData("webauthn.create", ch, origin), webauthn.Expect{Challenge: ch, Origin: origin, RPID: rpID}); !errors.Is(err, webauthn.ErrVerify) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
