package clikit

import (
	"go/build"
	"strings"
	"testing"
)

// V0.engine-state-extract: clikit is the shared CLI turn driver
// (V0.clikit-turn-driver); its only internal import is internal/cli.
func TestClikitImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/internal/"
	allowed := map[string]bool{
		mod + "cli": true,
	}
	for _, goos := range []string{"linux", "darwin"} {
		ctx := build.Default
		ctx.GOOS = goos
		p, err := ctx.ImportDir(".", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range p.Imports {
			if imp == "testing" {
				t.Errorf("clikit (%s) production code imports testing", goos)
			}
			if strings.HasPrefix(imp, mod) && !allowed[imp] {
				t.Errorf("clikit (%s) production code imports %s (allowed internal imports: cli)", goos, imp)
			}
		}
	}
}
