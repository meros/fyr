package core

import "testing"

// V0.local-merge-landed (4): a change with no PR whose branch has commits of
// its own that git has not shown on its base holds "settle when done" as an
// open PR would, also when the agent said it landed. Once git shows the merge
// (its record ended) it holds nothing.
func TestUnmergedBranchHoldsWorkDone(t *testing.T) {
	for _, c := range []struct {
		name  string
		ch    Change
		ended bool
		done  bool
	}{
		{"working, branch ahead", Change{Phase: PhaseWorking}, false, false},
		{"agent said landed, branch not merged", Change{Phase: PhaseLanded, PhaseBy: ByAgent}, false, false},
		{"git showed the merge", Change{Phase: PhaseLanded, PhaseBy: ByObserved}, true, true},
		{"abandoned by the agent", Change{Phase: PhaseAbandoned, PhaseBy: ByAgent}, false, true},
		{"dismissed by the owner", Change{Phase: PhaseWorking, Dismissed: true}, false, true},
		{"follows no record", Change{Phase: PhaseWorking}, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ch := c.ch
			ch.ID, ch.Kind, ch.Branch = "c_1", KindCode, "fix/a"
			th := &Thread{ID: "t_1"}
			if c.name != "follows no record" {
				ch.Observed = "r_1"
				th.Refs = []Ref{{ID: "r_1", Branch: "fix/a", Ended: c.ended}}
			}
			th.Changes = []Change{ch}
			if got := WorkDoneAt(th, ct0); got != c.done {
				t.Fatalf("WorkDoneAt = %v, want %v", got, c.done)
			}
		})
	}
}
