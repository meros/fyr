// Package gittest records the git command lines a test makes: Record puts a
// git on PATH that writes each call's argv and the environment Fyr sets on
// it, then runs the real git.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Rec is the record of the git calls since the last Reset.
type Rec struct {
	log  string
	root string
}

// Record makes every git started by this test (through PATH) log its call.
// root, when not empty, is written as $ROOT in the lines. It uses t.Setenv,
// so the test cannot be parallel.
func Record(t *testing.T, root string) *Rec {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	// One line a call: the environment Fyr sets, then argv. A git that git
	// starts itself (FYR_GITREC_IN) is not a call of Fyr's.
	script := `#!/bin/sh
if [ -z "$FYR_GITREC_IN" ]; then
  { printf 'locks=%s ssh=%s prompt=%s lc=%s |' "${GIT_OPTIONAL_LOCKS-}" "${GIT_SSH_COMMAND:+batch}" "${GIT_TERMINAL_PROMPT-}" "${LC_ALL-}"
    for a in "$@"; do printf ' %s' "$a"; done
    printf '\n'; } >> ` + shellQuote(log) + `
fi
FYR_GITREC_IN=1 exec ` + shellQuote(real) + ` "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return &Rec{log: log, root: root}
}

// Reset forgets the calls so far (a test's own setup).
func (r *Rec) Reset() { _ = os.Remove(r.log) }

// Lines are the calls since the last Reset, in order.
func (r *Rec) Lines() []string {
	b, _ := os.ReadFile(r.log)
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return nil
	}
	if r.root != "" {
		s = strings.ReplaceAll(s, r.root, "$ROOT")
	}
	return strings.Split(s, "\n")
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Golden compares lines with the file at path; FYR_UPDATE_GOLDEN=1 writes
// the file instead.
func Golden(t *testing.T, path string, lines []string) {
	t.Helper()
	got := strings.Join(lines, "\n") + "\n"
	if os.Getenv("FYR_UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("git calls differ from %s:\n%s", path, got)
	}
}
