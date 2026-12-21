package webauthn

import (
	"encoding/binary"
	"errors"
	"math"
)

// The subset of CBOR (RFC 8949) that an attestation object and a COSE key
// use: unsigned and negative integers, byte and text strings, arrays, maps and
// the simple values false, true and null, all of definite length. Anything
// else (indefinite lengths, tags, floats) is refused: a platform
// authenticator sends none of it here.

var errCBOR = errors.New("webauthn: malformed CBOR")

const (
	maxDepth = 8
	maxItems = 256 // entries of one array or map
)

// decodeCBOR reads one item from b and says how many bytes it took. Integers
// come back as int64, byte strings as []byte, text as string, arrays as
// []any and maps as map[any]any keyed by int64 or string.
func decodeCBOR(b []byte) (any, int, error) { return decodeItem(b, 0) }

func decodeItem(b []byte, depth int) (any, int, error) {
	if depth > maxDepth || len(b) == 0 {
		return nil, 0, errCBOR
	}
	major, info := b[0]>>5, b[0]&0x1f
	arg, n, err := argument(b, info)
	if err != nil {
		return nil, 0, err
	}
	switch major {
	case 0:
		if arg > math.MaxInt64 {
			return nil, 0, errCBOR
		}
		return int64(arg), n, nil
	case 1:
		if arg > math.MaxInt64 {
			return nil, 0, errCBOR
		}
		return -1 - int64(arg), n, nil
	case 2, 3:
		if arg > uint64(len(b)-n) {
			return nil, 0, errCBOR
		}
		end := n + int(arg)
		if major == 2 {
			return append([]byte(nil), b[n:end]...), end, nil
		}
		return string(b[n:end]), end, nil
	case 4:
		if arg > maxItems {
			return nil, 0, errCBOR
		}
		out := make([]any, 0, arg)
		for i := uint64(0); i < arg; i++ {
			v, m, err := decodeItem(b[n:], depth+1)
			if err != nil {
				return nil, 0, err
			}
			out, n = append(out, v), n+m
		}
		return out, n, nil
	case 5:
		if arg > maxItems {
			return nil, 0, errCBOR
		}
		out := make(map[any]any, arg)
		for i := uint64(0); i < arg; i++ {
			k, m, err := decodeItem(b[n:], depth+1)
			if err != nil {
				return nil, 0, err
			}
			n += m
			switch k.(type) {
			case int64, string:
			default:
				return nil, 0, errCBOR
			}
			if _, dup := out[k]; dup {
				return nil, 0, errCBOR
			}
			v, m, err := decodeItem(b[n:], depth+1)
			if err != nil {
				return nil, 0, err
			}
			out[k], n = v, n+m
		}
		return out, n, nil
	case 7:
		switch info {
		case 20:
			return false, 1, nil
		case 21:
			return true, 1, nil
		case 22:
			return nil, 1, nil
		}
	}
	return nil, 0, errCBOR
}

// argument reads the head's argument: in the info bits, or in the 1, 2, 4 or
// 8 bytes after them.
func argument(b []byte, info byte) (uint64, int, error) {
	switch {
	case info < 24:
		return uint64(info), 1, nil
	case info == 24 && len(b) >= 2:
		return uint64(b[1]), 2, nil
	case info == 25 && len(b) >= 3:
		return uint64(binary.BigEndian.Uint16(b[1:])), 3, nil
	case info == 26 && len(b) >= 5:
		return uint64(binary.BigEndian.Uint32(b[1:])), 5, nil
	case info == 27 && len(b) >= 9:
		return binary.BigEndian.Uint64(b[1:]), 9, nil
	}
	return 0, 0, errCBOR
}
