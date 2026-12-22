package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/roothelper"
)

func TestKeyAddNeedsRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("runs as root")
	}
	var out, errb bytes.Buffer
	code := run([]string{"key", "add", "--state", t.TempDir()}, strings.NewReader("{}"), &out, &errb)
	if code == 0 || !strings.Contains(errb.String(), "runs as root") {
		t.Fatalf("code %d: %s", code, errb.String())
	}
}

func TestServeRefusesWhatIsNotASocket(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"serve"}, nil, &out, &errb); code != 64 {
		t.Fatalf("serve without --owner: %d", code)
	}
}

// V0.root-any-host: Fyr gives the fingerprint only to a helper whose version
// line says it checks one.
func TestVersionSaysTheFingerprintIsChecked(t *testing.T) {
	var out, errb bytes.Buffer
	if run([]string{"--version"}, nil, &out, &errb); !strings.Contains(out.String(), roothelper.ChecksFingerprint) {
		t.Fatalf("%q", out.String())
	}
}
