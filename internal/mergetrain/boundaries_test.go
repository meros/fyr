package mergetrain

import (
	"go/build"
	"strings"
	"testing"
)

// V0.engine-state-extract: mergetrain is a pure planning and parsing package;
// it imports only the standard library (never testing or other fyr packages).
func TestMergetrainImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/"
	for _, goos := range []string{"linux", "darwin"} {
		ctx := build.Default
		ctx.GOOS = goos
		p, err := ctx.ImportDir(".", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range p.Imports {
			if imp == "testing" || strings.HasPrefix(imp, mod) {
				t.Errorf("mergetrain (%s) production code imports %s", goos, imp)
			}
		}
	}
}
