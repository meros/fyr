package peerlink

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveFile(t *testing.T) {
	t.Parallel()
	if ResolveFile("") != nil {
		t.Fatal("an empty path is no resolver")
	}
	path := filepath.Join(t.TempDir(), "resolve.json")
	res := ResolveFile(path)
	if got := res("host-a:443"); got != "" {
		t.Fatalf("a missing file maps nothing, got %q", got)
	}
	os.WriteFile(path, []byte(`{"host-a:443": "127.0.0.1:9443", "host-b": "10.0.0.2"}`), 0o600)
	for in, want := range map[string]string{
		"host-a:443":  "127.0.0.1:9443",
		"host-a:80":   "",
		"host-b:7778": "10.0.0.2:7778",
		"host-c:443":  "",
		"host-b":      "10.0.0.2", // an exact key matches as written
	} {
		if got := res(in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
	// read at each dial: a later write counts at once
	os.WriteFile(path, []byte(`{"host-c:443": "127.0.0.1:1"}`), 0o600)
	if got := res("host-c:443"); got != "127.0.0.1:1" {
		t.Fatalf("after a rewrite: %q", got)
	}
	os.WriteFile(path, []byte(`not json`), 0o600)
	if got := res("host-c:443"); got != "" {
		t.Fatalf("a file that is not JSON maps nothing, got %q", got)
	}
}
