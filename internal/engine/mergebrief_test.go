package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

const briefDiff = `diff --git a/web/src/card.tsx b/web/src/card.tsx
index 1..2 100644
--- a/web/src/card.tsx
+++ b/web/src/card.tsx
@@ -10,3 +10,4 @@ export function Card() {
   const a = 1;
+  const b = 2;
   return a;
 }
`

func briefHarness(t *testing.T) (*harness, string, *core.Change) {
	h := newHarness(t, time.Minute)
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	url := "https://github.com/acme/app/pull/9"
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Checks: "pass", Head: "a1b2c3d4", MergeState: "CLEAN"}, now)
		return nil
	})
	return h, id, changeOf(h, id, "pr:acme/app#9")
}

// V0.merge-brief: a merge ask carries the agent's brief and what Fyr read of
// the PR; a UI diff without a picture gets a hint, never a refusal; asking
// again with a newer brief updates the open card.
func TestMergeAskCarriesTheBrief(t *testing.T) {
	t.Parallel()
	h, id, c := briefHarness(t)
	reads := 0
	h.e.Forge = &fakeForge{e: h.e, t: t, mergeFacts: func(_ context.Context, u string, diff bool) (core.MergeFacts, string, error) {
		reads++
		if u != "https://github.com/acme/app/pull/9" {
			t.Errorf("read %s", u)
		}
		f := core.ReadFacts("a1b2c3d4", []core.DiffFile{{Path: "web/src/card.tsx", Additions: 1}, {Path: ".github/workflows/pr.yml", Additions: 2}}, 2, 3, 0)
		if !diff {
			return f, "", nil
		}
		return f, briefDiff, nil
	}}
	guardDeps(t, h.e) // V0.182: Fyr reads the PR outside the engine's lock
	brief := map[string]any{"what": "The card says more", "risk": "LOW", "riskWhy": "one component",
		"lookAt":   []any{map[string]any{"file": "web/src/card.tsx", "lines": "11", "why": "the new line"}},
		"verified": []any{"make test"}}
	out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "brief": brief, "after": "follow up"})
	if isErr {
		t.Fatalf("change_request: %s", out)
	}
	if !strings.Contains(out, "touches UI files") {
		t.Fatalf("no hint for a UI diff without a picture: %s", out)
	}
	th, _ := h.e.Thread(id)
	d := th.Decisions[0].Effect
	if d.Brief == nil || d.Brief.Risk != core.RiskLow || d.Brief.What != "The card says more" {
		t.Fatalf("brief: %+v", d.Brief)
	}
	if !strings.Contains(d.Brief.LookAt[0].Hunk, "+  const b = 2;") {
		t.Fatalf("hunk: %q", d.Brief.LookAt[0].Hunk)
	}
	if d.Facts == nil || d.Facts.Files != 2 || strings.Join(d.Facts.Kinds, ",") != "ui,workflows" || len(d.Facts.Sensitive) != 1 {
		t.Fatalf("facts: %+v", d.Facts)
	}

	// The same ask with shots: one card, the newer brief, no hint.
	brief["evidence"] = []any{map[string]any{"attachment": "att1", "label": "before", "pair": "desktop"}, map[string]any{"attachment": "att2", "label": "after", "pair": "desktop"}}
	out, isErr = callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "brief": brief, "after": "follow up"})
	if isErr || !strings.Contains(out, "newer brief") || strings.Contains(out, "touches UI files") {
		t.Fatalf("re-ask: %v %s", isErr, out)
	}
	th, _ = h.e.Thread(id)
	if len(th.Decisions) != 1 || len(th.Decisions[0].Effect.Brief.Evidence) != 2 || th.Decisions[0].Effect.Brief.Evidence[0].Source != "agent" {
		t.Fatalf("re-ask did not update the card: %+v", th.Decisions)
	}
	if reads != 2 {
		t.Fatalf("Fyr read the PR %d times, want once per ask", reads)
	}
}

// A merge ask stays valid without a brief and without Fyr's read; a bad risk
// is refused with a line the agent can act on.
func TestMergeBriefOptional(t *testing.T) {
	t.Parallel()
	h, id, c := briefHarness(t)
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "brief": map[string]any{"risk": "spicy"}, "after": "follow up"}); !isErr || !strings.Contains(out, "low, medium or high") {
		t.Fatalf("a bad risk was not refused: %s", out)
	}
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr || strings.Contains(out, "Tip") {
		t.Fatalf("plain ask: %v %s", isErr, out)
	}
	th, _ := h.e.Thread(id)
	if th.Decisions[0].Effect.Brief != nil || th.Decisions[0].Effect.Facts != nil {
		t.Fatalf("a plain ask grew a brief: %+v", th.Decisions[0].Effect)
	}
}

func TestChangeRequestDescAsksForABrief(t *testing.T) {
	for _, w := range []string{"brief", "before/after", "lookAt", "verified"} {
		if !strings.Contains(ChangeRequestDesc, w) {
			t.Errorf("change_request's description does not mention %q", w)
		}
	}
}
