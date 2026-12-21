package webauthn

import "testing"

func TestCBORRefusesWhatItDoesNotTake(t *testing.T) {
	for name, b := range map[string][]byte{
		"empty":            {},
		"indefinite bytes": {0x5f, 0x41, 0x00, 0xff},
		"tag":              {0xc0, 0x00},
		"float":            {0xf9, 0x3c, 0x00},
		"short string":     {0x45, 'a', 'b'},
		"huge length":      {0x5b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		"dup key":          {0xa2, 0x01, 0x00, 0x01, 0x00},
		"array key":        {0xa1, 0x80, 0x00},
		"too deep":         {0x81, 0x81, 0x81, 0x81, 0x81, 0x81, 0x81, 0x81, 0x81, 0x81, 0x00},
		"too many":         {0x99, 0x10, 0x00},
	} {
		if _, _, err := decodeCBOR(b); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	v, n, err := decodeCBOR([]byte{0xa2, 0x63, 'f', 'm', 't', 0x64, 'n', 'o', 'n', 'e', 0x20, 0xf5, 0xff})
	m, _ := v.(map[any]any)
	if err != nil || n != 12 || m["fmt"] != "none" || m[int64(-1)] != true {
		t.Fatalf("%v %d %v", v, n, err)
	}
}

func FuzzDecodeCBOR(f *testing.F) {
	f.Add([]byte{0xa1, 0x01, 0x02})
	f.Fuzz(func(t *testing.T, b []byte) {
		if _, n, err := decodeCBOR(b); err == nil && (n <= 0 || n > len(b)) {
			t.Fatalf("took %d of %d bytes", n, len(b))
		}
		parseAuthData(b, true)
		parseCOSE(b)
	})
}
