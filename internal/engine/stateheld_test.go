package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// V0.state-held-ask: change_list, in both scopes, and fyr_state say that a
// merge ask is held and why.
func TestToolsShowAHeldMergeAsk(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("merge https://github.com/acme/app/pull/42")
	th := h.wait(id, "held", func(t core.Thread, _ core.Attention) bool { return len(t.HeldAsks) == 1 && !t.Running })
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"fyr_state", map[string]any{}},
		{"change_list", map[string]any{}},
		{"change_list", map[string]any{"scope": "project"}},
	} {
		out, isErr := callAs(t, h.e, id, c.tool, c.args)
		if isErr || !strings.Contains(out, th.Changes[0].ID) || strings.Count(out, "merge ask held: ") != 1 {
			t.Errorf("%s %v: %s", c.tool, c.args, out)
		}
	}
}
