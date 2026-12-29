package heavy

import (
	"os"
	"path/filepath"
	"testing"
)

// V0.format-not-heavy: a formatter is never learned as heavy work, and one
// that was learned is dropped at load (Trivial).
func TestAFormatterIsNotHeavy(t *testing.T) {
	for _, p := range []string{"cargo fmt", `cargo \+nightly fmt`, "gofmt", "rustfmt"} {
		if !Trivial(p) {
			t.Errorf("Trivial(%q) = false", p)
		}
	}
	for _, p := range []string{"cargo build", "cargo clippy", "cargo fmtx", "go test"} {
		if Trivial(p) {
			t.Errorf("Trivial(%q) = true", p)
		}
	}
	if p, _ := Suggest("cargo fmt --all -- --check"); p != "" {
		t.Errorf("Suggest(cargo fmt) = %q", p)
	}
	if p, _ := Suggest("tools/gen all && cargo fmt --all"); p != "tools/gen all" {
		t.Errorf("Suggest teaches %q, want the command before the formatter", p)
	}
}

// V0.format-not-heavy: a syntax check runs nothing of the script.
func TestASyntaxCheckOfAHeavyScriptIsNotHeavy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gate.sh"), []byte("#!/bin/bash\ncargo nextest run\n"), 0o755); err != nil { // never run
		t.Fatal(err)
	}
	m, err := New(Defaults)
	if err != nil {
		t.Fatal(err)
	}
	for cmd, heavy := range map[string]bool{
		"bash -n gate.sh":            false,
		"sh -en gate.sh":             false,
		"bash gate.sh":               true,
		"bash -e gate.sh":            true,
		"bash --norc gate.sh":        true,
		"bash -n gate.sh; ./gate.sh": true,
	} {
		if class, _ := m.MatchIn(dir, cmd); (class != "") != heavy {
			t.Errorf("%q: class %q, want heavy %v", cmd, class, heavy)
		}
	}
}
