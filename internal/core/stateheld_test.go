package core

import (
	"strings"
	"testing"
	"time"
)

// V0.state-held-ask: an agent whose merge ask Fyr holds reads in fyr_state
// that the ask is recorded and what it waits for.
func TestStateTextShowsAHeldMergeAsk(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	th, _ := heldAsk(t, now)
	const line = "\n  merge ask held: Waiting for CI: 2 of 5 checks done\n"
	for _, about := range []string{"", "changes", th.Changes[0].ID} {
		st, err := StateText(th, about, now)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(st, line) != 1 {
			t.Errorf("about %q does not say once that the ask is held:\n%s", about, st)
		}
	}
	if st, _ := StateText(th, "thread", now); !strings.Contains(st, " · 1 merge ask(s) held") || strings.Contains(st, "wait for the owner") {
		t.Errorf("the thread line: %s", st)
	}

	// green: the ask is the owner's question, no longer held
	later := now.Add(time.Minute)
	th, _, _, err := Reduce(th, &View{}, askPR(later, func(p *PR) { p.Checks, p.MergeState, p.ChecksDone = ChecksPass, "CLEAN", 5 }), later)
	if err != nil || len(th.Decisions) != 1 {
		t.Fatalf("the ask did not open: %v %+v", err, th.Decisions)
	}
	if st, _ := StateText(th, "", later); strings.Contains(st, "held") || !strings.Contains(st, "1 question(s) wait for the owner") {
		t.Errorf("an open ask still reads as held: %s", st)
	}
}

// V0.state-held-ask: only the change the ask is about says it.
func TestStateTextHeldAskIsOnItsOwnChange(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	th, _ := heldAsk(t, now)
	th.Changes = append(th.Changes, Change{ID: "c_other", Title: "Other", Kind: th.Changes[0].Kind, Phase: PhaseWorking, UpdatedAt: now})
	st, err := StateText(th, "c_other", now)
	if err != nil || strings.Contains(st, "held") {
		t.Fatalf("%v %s", err, st)
	}
}

// V0.state-held-ask: the workspace manifest says it on the change's line.
func TestWorkspaceTextShowsAHeldMergeAsk(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	th, _ := heldAsk(t, now)
	if l := formatWorkspaceChange("t1", th, &th.Changes[0], nil, nil); !strings.Contains(l, " · mergeAsk=held(Waiting for CI: 2 of 5 checks done)") {
		t.Fatalf("line: %s", l)
	}
	th.HeldAsks = nil
	if l := formatWorkspaceChange("t1", th, &th.Changes[0], nil, nil); strings.Contains(l, "mergeAsk") {
		t.Fatalf("line: %s", l)
	}
}
