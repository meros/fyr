package webauthn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"math/big"
)

// COSE algorithm ids (RFC 9053) a passkey may use here.
const (
	AlgES256 int64 = -7
	AlgEdDSA int64 = -8
	AlgRS256 int64 = -257
)

// Algs are the algorithms the front asks for, in its order of preference.
var Algs = []int64{AlgES256, AlgEdDSA, AlgRS256}

type coseKey struct {
	alg int64
	ec  *ecdsa.PublicKey
	ed  ed25519.PublicKey
	rsa *rsa.PublicKey
}

// parseCOSE reads a COSE_Key (RFC 9052 7) of one of Algs.
func parseCOSE(b []byte) (coseKey, error) {
	v, n, err := decodeCBOR(b)
	if err != nil || n != len(b) {
		return coseKey{}, fail("the public key is not one CBOR map")
	}
	m, ok := v.(map[any]any)
	if !ok {
		return coseKey{}, fail("the public key is not a map")
	}
	num := func(k int64) (int64, bool) { x, ok := m[k].(int64); return x, ok }
	bin := func(k int64) []byte { x, _ := m[k].([]byte); return x }
	kty, _ := num(1)
	alg, ok := num(3)
	if !ok {
		return coseKey{}, fail("the public key names no algorithm")
	}
	crv, _ := num(-1)
	k := coseKey{alg: alg}
	switch {
	case kty == 2 && alg == AlgES256 && crv == 1:
		x, y := bin(-2), bin(-3)
		if len(x) != 32 || len(y) != 32 {
			return coseKey{}, fail("a P-256 key of the wrong size")
		}
		k.ec, err = ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
		if err != nil {
			return coseKey{}, fail("a P-256 key not on the curve")
		}
	case kty == 1 && alg == AlgEdDSA && crv == 6:
		x := bin(-2)
		if len(x) != ed25519.PublicKeySize {
			return coseKey{}, fail("an Ed25519 key of the wrong size")
		}
		k.ed = ed25519.PublicKey(x)
	case kty == 3 && alg == AlgRS256:
		nb, eb := bin(-1), bin(-2)
		e := new(big.Int).SetBytes(eb)
		if len(nb)*8 < 2048 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 || e.Bit(0) == 0 {
			return coseKey{}, fail("an RSA key that is too small or has a bad exponent")
		}
		k.rsa = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: int(e.Int64())}
	default:
		return coseKey{}, fail("key type %d with algorithm %d is not one Fyr takes", kty, alg)
	}
	return k, nil
}

func (k coseKey) verify(msg, sig []byte) bool {
	switch {
	case k.ec != nil:
		sum := sha256.Sum256(msg)
		return ecdsa.VerifyASN1(k.ec, sum[:], sig)
	case k.ed != nil:
		return ed25519.Verify(k.ed, msg, sig)
	case k.rsa != nil:
		sum := sha256.Sum256(msg)
		return rsa.VerifyPKCS1v15(k.rsa, crypto.SHA256, sum[:], sig) == nil
	}
	return false
}

// KeyAlg checks that b is a COSE_Key Fyr takes and returns its algorithm:
// for a key kept somewhere other than a Register result (fyr-root's list,
// V0.root-helper).
func KeyAlg(b []byte) (int64, error) {
	k, err := parseCOSE(b)
	return k.alg, err
}
