package heavy

import "testing"

// V0.short-class: a word left over from the line's syntax is no command. A
// learned "HEAD" (from `git diff $(git merge-base a b) HEAD`) held any line
// with such a segment for minutes.
func TestALeftoverWordIsNoClass(t *testing.T) {
	for _, cmd := range []string{"git diff $(git merge-base origin/main x) HEAD", "sed -n $(wc -l < a),1 a"} {
		if p, _ := Suggest(cmd); p != "" {
			t.Errorf("%s taught %q", cmd, p)
		}
	}
	for _, p := range []string{"HEAD", ",1"} {
		if !Trivial(p) {
			t.Errorf("%q is kept at load", p)
		}
	}
	for _, p := range []string{"R CMD", "Rscript a\\.R", "make test"} {
		if Trivial(p) {
			t.Errorf("%q is dropped", p)
		}
	}
}
