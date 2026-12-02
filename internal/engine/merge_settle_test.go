package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// V0.merge-settle: change_request's settle: true stores the intent on the
// change with the project's "Agent says done" as the engine reads it; without
// it nothing is stored.
func TestChangeRequestSettleReadsTheProject(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	h := newHarness(t, time.Minute)
	ws := filepath.Join(h.dir, "acme")
	os.MkdirAll(ws, 0o755)
	h.cmd("project.create", "", core.Args{"name": "acme", "folder": ws})
	ask := func(name string, n int, settle bool) *core.Change {
		id := h.cmd("thread.create", "", core.Args{"cwd": ws, "text": name}).ThreadID
		h.wait(id, "done", state(core.Done))
		url := "https://github.com/acme/app/pull/" + string(rune('0'+n))
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: n, State: "OPEN", Checks: core.ChecksPending, Head: head, MergeState: "CLEAN"}, now)
			return nil
		})
		c := changeOf(h, id, "pr:acme/app#"+string(rune('0'+n)))
		args := map[string]any{"change": c.ID, "ask": "merge"}
		if settle {
			args["settle"] = true
		}
		out, isErr := callAs(t, h.e, id, "change_request", args)
		if isErr || settle != strings.Contains(out, "acts as if you called settle_request") {
			t.Fatalf("change_request settle=%v: %v %q", settle, isErr, out)
		}
		return changeOf(h, id, c.ID)
	}
	if c := ask("x1", 1, false); c.SettleOnLand != nil {
		t.Fatalf("an ask without settle stored one: %+v", c.SettleOnLand)
	}
	if c := ask("x2", 2, true); c.SettleOnLand == nil || c.SettleOnLand.Auto || c.SettleOnLand.Why != "PR #2 merged" {
		t.Fatalf("Ask me: %+v", c.SettleOnLand)
	}
	p := projectOf(h.e, h.cmd("thread.create", "", core.Args{"cwd": ws, "text": "x4"}).ThreadID)
	if up := h.e.Command(api.Cmd{CommandID: "u1", Action: "project.update", Args: core.Args{"id": p.ID, "agentSettle": "auto"}}); !up.OK {
		t.Fatalf("%+v", up)
	}
	if c := ask("x3", 3, true); c.SettleOnLand == nil || !c.SettleOnLand.Auto {
		t.Fatalf("Settle: %+v", c.SettleOnLand)
	}
}
