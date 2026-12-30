package rootrun

import (
	"go/build"
	"strings"
	"testing"
)

// rootrun owns a host's Run as root state without
// coupling back to engine, store, stream, agent, or network layers.
func TestRootrunImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/internal/"
	allowed := map[string]bool{
		mod + "core":       true,
		mod + "keptrun":    true, // a leaf too: a command that outlives fyrd
		mod + "proc":       true,
		mod + "procfs":     true,
		mod + "roothelper": true,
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
				t.Errorf("rootrun (%s) production code imports testing", goos)
			}
			if strings.HasPrefix(imp, mod) && !allowed[imp] {
				t.Errorf("rootrun (%s) production code imports %s (allowed internal imports: core, keptrun, proc, procfs, roothelper)", goos, imp)
			}
		}
	}
}
