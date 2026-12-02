package engine

import (
	"go/build"
	"testing"
)

// V0.engine-boundaries: the engine's production code links neither the
// testing package (the daemon would carry it) nor the agent manager (git and
// worktree helpers live in internal/gitwt; the manager is reached through the
// Agents interface).
func TestEngineImports(t *testing.T) {
	t.Parallel()
	p, err := build.Default.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range p.Imports {
		switch imp {
		case "testing", "github.com/meros/fyr/internal/agent":
			t.Errorf("engine production code imports %s", imp)
		}
	}
}
