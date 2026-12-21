package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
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
