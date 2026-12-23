package providerpick

import (
	"go/build"
	"strings"
	"testing"
)

// V0.engine-state-extract: providerpick is a pure selection package
// (V0.providerpick-package); its only internal imports are core, provider,
// and quota.
func TestProviderpickImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/internal/"
	allowed := map[string]bool{
		mod + "core":     true,
		mod + "provider": true,
		mod + "quota":    true,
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
				t.Errorf("providerpick (%s) production code imports testing", goos)
			}
			if strings.HasPrefix(imp, mod) && !allowed[imp] {
				t.Errorf("providerpick (%s) production code imports %s (allowed internal imports: core, provider, quota)", goos, imp)
			}
		}
	}
}
