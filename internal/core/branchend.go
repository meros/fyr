package core

// A thread's own code change that no host record follows (V0.landed-by-proof):
// change_open named its branch, and the git observer never saw it ahead of
// its base at a run's end (the work was committed and merged in one run, the
// worktree moved to another branch, or nothing was committed). Nothing read
// its branch again, so it stayed working long after its work was over. The
// git observer now reads the branch of such a change too, and sends
// KindChangeBranchEnded when git proves it landed, or when the branch is gone
// and the thread has settled.

import (
	"time"
)

// KindChangeBranchEnded is the git observer's word that the branch of a
// thread's own change ended (args BranchEnd).
const KindChangeBranchEnded = "change.branchEnded"

// BranchEnd is how the branch of a thread's own change ended: Merged when git
// proves its work is on the base, else gone without that proof.
type BranchEnd struct {
	Change string
	Merged bool
}

func init() {
	RegisterKind(&InputKind{Name: KindChangeBranchEnded, From: observed, Untouched: true, Reduce: reduceBranchEnded})
}

// BranchEndable reports a thread's change whose branch only the git observer
// can end: code on a branch, in flight, with no PR, not marked done by the
// owner, and following no host record in flight (that record's end reaches
// it).
func BranchEndable(t *Thread, c *Change) bool {
	return c.Kind == KindCode && c.Branch != "" && c.Phase.InFlight() && !c.HasForgeItem() && !c.MarkedDone() && freeToLink(t, c)
}

// EndsGone reports a thread whose changes may end on a gone branch alone: a
// settled thread works on nothing, so a branch that went without a merge is
// work that stopped. A live thread may not have made its branch yet.
func EndsGone(t *Thread) bool { return t.Settle.At != nil }

// reduceBranchEnded lands the change on a proven merge, and abandons it on a
// gone branch in a settled thread.
func reduceBranchEnded(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[BranchEnd](in)
	if err != nil {
		return Result{}, err
	}
	t := r.T
	c := findByID(t, a.Change)
	if c == nil || !BranchEndable(t, c) || (!a.Merged && !EndsGone(t)) {
		return Result{}, nil
	}
	phase := PhaseAbandoned
	if a.Merged {
		phase = PhaseLanded
	}
	// a fact read later is no news: the thread keeps its place in the
	// owner's list (ActivityAt), and a settled one stays settled.
	at := t.ActivityAt
	setPhase(t, c, phase, ByObserved, now)
	t.ActivityAt = at
	// Pushed and clean described the branch before it ended.
	dropObserved(c, CondPushed, CondClean)
	return Result{}, nil
}
