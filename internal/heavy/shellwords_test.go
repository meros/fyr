package heavy

import "testing"

// V0.shell-words-not-heavy: a line's class is its work, never the shell word
// that ends it.
func TestShellWordsAreNotHeavy(t *testing.T) {
	for _, p := range []string{"break", `exit \$r`, "exit 1", "continue", "return 0", "trap", "read line", "local r", "shift", "eval"} {
		if !Trivial(p) {
			t.Errorf("%q is not trivial", p)
		}
	}
	for _, p := range []string{"breakpad build", "exitcheck run", "readelf-all", "cargo nextest"} {
		if Trivial(p) {
			t.Errorf("%q is trivial", p)
		}
	}
	for cmd, want := range map[string]string{
		`make bench; r=$?; exit $r`:                  "make bench",
		`for i in 1 2; do ./soak run || break; done`: `\./soak run`,
	} {
		if got, _ := Suggest(cmd); got != want {
			t.Errorf("Suggest(%q) = %q, want %q", cmd, got, want)
		}
	}
}
