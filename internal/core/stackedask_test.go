package core

import (
	"strings"
	"testing"
	"time"
)

// V0.stacked-merge-ask: a merge ask on a PR whose base is the head of another
// open PR Fyr tracks is not asked (closed with the parent's number), at the
// ask and when the poller reads the fact after the ask was held. A PR into a
// long-lived branch no open PR has as its head merges into its base as before.
func TestMergeAskOnStackedPRIsNotAsked(t *testing.T) {
	now := time.Date(2026, 12, 1, 19, 0, 0, 0, time.UTC)
	stacked := func(p *PR) { p.Base = "parent-branch"; p.BaseOpen = 798; p.Checks = ChecksPass; p.MergeState = "CLEAN" }

	// At the ask: refused with the reason and the next step.
	th, _, _, err := Reduce(&Thread{ID: "t1"}, &View{}, askPR(now, stacked), now)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, After: "follow up"}}, now)
	if err == nil || !strings.Contains(err.Error(), "its base parent-branch is still open as #798") || !strings.Contains(err.Error(), "ask to merge #798 first") {
		t.Fatalf("a stacked PR's merge ask was not refused: %v", err)
	}

	// Held while CI ran, then green with the parent still open: closed, not opened.
	th, _ = heldAsk(t, now)
	th, _, res, err := Reduce(th, &View{}, askPR(now.Add(time.Minute), stacked), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 0 || len(th.HeldAsks) != 0 {
		t.Fatalf("a stacked PR's held ask opened or stayed: %+v %+v", th.Decisions, th.HeldAsks)
	}
	d := hasEvent(res, "decision.closed")
	if d == nil || !strings.Contains(d["answer"].(string), "Not asked: its base parent-branch is still open as #798") {
		t.Fatalf("closed %+v", d)
	}

	// A PR into a release branch that no open PR has as its head opens.
	th, _ = heldAsk(t, now)
	th, _, _, err = Reduce(th, &View{}, askPR(now.Add(time.Minute), func(p *PR) {
		p.Base = "release-1"
		p.Checks = ChecksPass
		p.MergeState = "CLEAN"
	}), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 1 {
		t.Fatalf("a PR into a release branch was not asked: %+v", th.HeldAsks)
	}
}
