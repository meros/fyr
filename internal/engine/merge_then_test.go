package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// V0.merge-then-stage: change_request's then names a stage of the project's
// playbook; the tool refuses an unknown one and stores the word with the
// stage's condition (deploy for a live stage).
func TestChangeRequestThenReadsThePlaybook(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	h, pid, _ := playbookProject(t)
	for _, e := range []core.Args{
		{"id": pid, "slot": "stage", "name": "dev", "how": "automatic on merge"},
		{"id": pid, "slot": "stage", "name": "prod", "how": "a release tag", "live": true},
	} {
		if r := h.cmd(core.KindProjectLearn, "", e); !r.OK {
			t.Fatalf("%+v", r)
		}
	}
	p := projectByID(h, pid)
	ask := func(n int, then string) (string, bool, *core.Change) {
		id := h.cmd("thread.create", "", core.Args{"cwd": p.Folder, "text": "x"}).ThreadID
		h.wait(id, "done", state(core.Done))
		url := "https://github.com/acme/app/pull/" + string(rune('0'+n))
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: n, State: "OPEN", Checks: core.ChecksPending, Head: head, MergeState: "CLEAN"}, now)
			return nil
		})
		c := changeOf(h, id, "pr:acme/app#"+string(rune('0'+n)))
		out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "then": then})
		return out, isErr, changeOf(h, id, c.ID)
	}
	if out, isErr, c := ask(1, "staging"); !isErr || !strings.Contains(out, "dev") || c.ThenOnLand != nil {
		t.Fatalf("an unknown stage: %v %q %+v", isErr, out, c.ThenOnLand)
	}
	out, isErr, c := ask(2, "dev")
	if isErr || !strings.Contains(out, "wakes you when it reaches dev") || c.ThenOnLand == nil || c.ThenOnLand.Type != core.CondDeployTo("dev") {
		t.Fatalf("dev: %v %q %+v", isErr, out, c.ThenOnLand)
	}
	if _, isErr, c := ask(3, "prod"); isErr || c.ThenOnLand == nil || c.ThenOnLand.Type != core.CondDeploy {
		t.Fatalf("prod: %v %+v", isErr, c.ThenOnLand)
	}
}
