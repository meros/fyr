package gitwt

import (
	"go/build"
	"testing"
)

// V0.engine-state-extract: internal/gitwt is the git checkout and worktree
// adapter; it never imports engine, agent, server, front, store, github,
// ghclient, guard, slots, or testing.
func TestGitwtImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/internal/"
	forbid := map[string]bool{
		"testing":        true,
		mod + "engine":   true,
		mod + "agent":    true,
		mod + "server":   true,
		mod + "front":    true,
		mod + "store":    true,
		mod + "github":   true,
		mod + "ghclient": true,
		mod + "guard":    true,
		mod + "slots":    true,
	}
	for _, goos := range []string{"linux", "darwin"} {
		ctx := build.Default
		ctx.GOOS = goos
		p, err := ctx.ImportDir(".", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range p.Imports {
			if forbid[imp] {
				t.Errorf("internal/gitwt (%s) production code imports %s", goos, imp)
			}
		}
	}
}
