package github

import (
	"go/build"
	"testing"
)

// V0.engine-state-extract: internal/github is the GitHub forge adapter; it
// never imports engine, agent, server, front, store, gitwt, guard, slots, or
// testing.
func TestGithubImports(t *testing.T) {
	t.Parallel()
	const mod = "github.com/meros/fyr/internal/"
	forbid := map[string]bool{
		"testing":      true,
		mod + "engine": true,
		mod + "agent":  true,
		mod + "server": true,
		mod + "front":  true,
		mod + "store":  true,
		mod + "gitwt":  true,
		mod + "guard":  true,
		mod + "slots":  true,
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
				t.Errorf("internal/github (%s) production code imports %s", goos, imp)
			}
		}
	}
}
