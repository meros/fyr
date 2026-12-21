package adapters

import (
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// Every built-in adapter has a binary and a config folder of its own, and a
// launch without an override runs that binary.
func TestBuiltinAdaptersDeclareTheirDefaults(t *testing.T) {
	want := map[string]string{"claude": "claude", "agy": "agy", "pi": "pi"}
	for _, a := range All() {
		if got := a.DefaultBinary(); got != want[a.ID()] {
			t.Errorf("%s: DefaultBinary = %q, want %q", a.ID(), got, want[a.ID()])
		}
		if a.DefaultConfigDir() == "" {
			t.Errorf("%s: no DefaultConfigDir", a.ID())
		}
		if got := cli.BinaryOf("", a); got != a.DefaultBinary() {
			t.Errorf("%s: BinaryOf without override = %q", a.ID(), got)
		}
		if got := cli.BinaryOf("wrap-x", a); got != "wrap-x" {
			t.Errorf("%s: BinaryOf keeps no override: %q", a.ID(), got)
		}
	}
}

func TestGetNamesAnUnknownID(t *testing.T) {
	if _, err := Get("nope"); err == nil || err.Error() != `no CLI adapter "nope"` {
		t.Fatalf("Get(nope) = %v", err)
	}
	if a, err := Get(""); err != nil || a.ID() != Default {
		t.Fatalf("Get(\"\") = %v, %v", a, err)
	}
}
