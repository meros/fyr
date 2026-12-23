package tools

import (
	"go/build"
	"strings"
	"testing"
)

// V0.engine-state-extract: internal/engine/tools reaches the engine only
// through Host; it never imports engine, agent, store, stream, server, front,
// forge/git adapters, or testing.
func TestToolsImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/internal/"
	forbid := map[string]bool{
		"testing":        true,
		mod + "engine":   true,
		mod + "agent":    true,
		mod + "store":    true,
		mod + "stream":   true,
		mod + "server":   true,
		mod + "front":    true,
		mod + "github":   true,
		mod + "ghclient": true,
		mod + "git":      true,
		mod + "gitwt":    true,
		mod + "guard":    true,
		mod + "slots":    true,
		mod + "hostload": true,
	}
	for _, goos := range []string{"linux", "darwin"} {
		ctx := build.Default
		ctx.GOOS = goos
		p, err := ctx.ImportDir(".", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range p.Imports {
			if forbid[imp] || strings.HasPrefix(imp, mod+"engine/") {
				t.Errorf("internal/engine/tools (%s) production code imports %s", goos, imp)
			}
		}
	}
}
