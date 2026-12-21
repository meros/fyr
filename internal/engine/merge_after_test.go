package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/engine/tools"
)

// V0.merge-post-intent, SPEC 5.12: change_request {ask: "merge"} requires
// exactly one of settle, then, or after; after is stored on the change and
// shown in fyr_state and change_list.
func TestChangeRequestPostMergeIntent(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	h, pid, _ := playbookProject(t)
	if r := h.cmd(core.KindProjectLearn, "", core.Args{"id": pid, "slot": "stage", "name": "dev", "how": "automatic on merge"}); !r.OK {
		t.Fatalf("%+v", r)
	}
	p := projectByID(h, pid)
	id := h.cmd("thread.create", "", core.Args{"cwd": p.Folder, "text": "x"}).ThreadID
	h.wait(id, "done", state(core.Done))
	url := "https://github.com/acme/app/pull/55"
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: 55, State: "OPEN", Checks: core.ChecksPending, Head: head, MergeState: "CLEAN"}, now)
		return nil
	})
	c := changeOf(h, id, "pr:acme/app#55")

	// Missing intent is refused with an error naming all three options.
	out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge"})
	if !isErr {
		t.Fatalf("merge without intent succeeded: %q", out)
	}
	for _, w := range []string{"settle", "then", "after"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing-intent error %q lacks %q", out, w)
		}
	}

	// Whitespace-only after is refused.
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "   "}); !isErr {
		t.Fatalf("whitespace after succeeded: %q", out)
	}

	// Mutually exclusive combinations are refused.
	for _, args := range []map[string]any{
		{"change": c.ID, "ask": "merge", "settle": true, "after": "open cleanup PR"},
		{"change": c.ID, "ask": "merge", "then": "dev", "after": "open cleanup PR"},
		{"change": c.ID, "ask": "merge", "settle": true, "then": "dev"},
	} {
		if out, isErr := callAs(t, h.e, id, "change_request", args); !isErr {
			t.Fatalf("exclusive args %v succeeded: %q", args, out)
		}
	}

	// Valid after is stored on the change and shown in fyr_state and change_list.
	out, isErr = callAs(t, h.e, id, "change_request", map[string]any{
		"change": c.ID, "ask": "merge", "after": "cut release tag and verify next build",
	})
	if isErr {
		t.Fatalf("merge with after failed: %q", out)
	}
	if !strings.Contains(out, "cut release tag and verify next build") {
		t.Errorf("reply does not echo after note: %q", out)
	}
	if got := changeOf(h, id, c.ID).AfterOnLand; got != "cut release tag and verify next build" {
		t.Fatalf("AfterOnLand = %q", got)
	}
	stateOut, isErr := callAs(t, h.e, id, "fyr_state", map[string]any{"about": "changes"})
	if isErr || !strings.Contains(stateOut, "after merge: cut release tag and verify next build") {
		t.Fatalf("fyr_state missing after merge: err=%v %q", isErr, stateOut)
	}
	listOut, isErr := callAs(t, h.e, id, "change_list", map[string]any{})
	if isErr || !strings.Contains(listOut, "after merge: cut release tag and verify next build") {
		t.Fatalf("change_list missing after merge: err=%v %q", isErr, listOut)
	}
}

func TestToolDescriptionsCoverPostMergeIntentAndSettleSteering(t *testing.T) {
	t.Parallel()
	for _, w := range []string{"settle: true", `then: "<stage>"`, `after: "<short next step>"`, "requires"} {
		if !strings.Contains(ChangeRequestDesc, w) {
			t.Errorf("ChangeRequestDesc lacks %q", w)
		}
	}
	for _, w := range []string{"kind", "open-ended", "answered", "settle: true on that call"} {
		if !strings.Contains(tools.SettleRequestDesc, w) {
			t.Errorf("SettleRequestDesc lacks %q", w)
		}
	}
}
