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
	"slices"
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

// KindChangeBranchHeld is the git observer's word on what the branch of a
// settled thread's own change still holds (args BranchHeld), so that the
// change says why it is open (V0.settled-open-changes).
const KindChangeBranchHeld = "change.branchHeld"

// BranchLeft is what a branch that is still there holds, with the worktrees
// that have it: its full tip, the commits that are not on its base and those
// not pushed, the changed files not committed, and the commits made on no
// branch in the change's own worktree.
type BranchLeft struct {
	Tip                           string
	Ahead, Unpushed, Dirty, Stray int
}

// Clean reports that no worktree holds work the branch does not.
func (l BranchLeft) Clean() bool { return l.Dirty == 0 && l.Stray == 0 }

// Empty reports a branch with nothing beyond its base, in no worktree either.
func (l BranchLeft) Empty() bool { return l.Ahead == 0 && l.Clean() }

// BranchHeld is what the branch of a change holds. Clear drops what an
// earlier pass said: the thread works again, so it is old.
type BranchHeld struct {
	Change string
	Left   BranchLeft
	Clear  bool
}

// RepoCommit names a commit of a GitHub repo ("owner/name", its full id).
type RepoCommit struct{ Repo, SHA string }

func init() {
	RegisterKind(&InputKind{Name: KindChangeBranchHeld, From: observed, Untouched: true, Reduce: reduceBranchHeld})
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

// reduceBranchHeld puts what a settled thread's change holds on it as pushed
// and clean. A fact read later is no news: neither the change nor the thread
// moves in a list.
func reduceBranchHeld(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[BranchHeld](in)
	if err != nil {
		return Result{}, err
	}
	c := findByID(r.T, a.Change)
	switch {
	case c == nil || !BranchEndable(r.T, c):
	case a.Clear:
		dropObserved(c, CondPushed, CondClean)
	case EndsGone(r.T):
		workConditions(c, a.Left.Unpushed+a.Left.Stray, a.Left.Dirty, now)
	}
	return Result{}, nil
}

// HoldsRead reports a change with pushed or clean as an observer read them.
func HoldsRead(c *Change) bool {
	for _, typ := range []CondType{CondPushed, CondClean} {
		if k := condition(c, typ); k != nil && k.Source == ByObserved {
			return true
		}
	}
	return false
}

// AtRest reports a change left open in a settled thread: nobody works on it
// now (V0.settled-open-changes). A host record is not the thread's own: the
// caller that knows each thread that shows it says so (ChangeLineAt).
func AtRest(t *Thread, c *Change) bool {
	return t.Settle.At != nil && c.Phase.InFlight() && !c.IsDone() &&
		!slices.ContainsFunc(t.Refs, func(x Ref) bool { return x.ID == c.ID })
}

// openPhase is a change's phase for an agent's list. At rest it says that the
// thread is settled, and "working" is never the word.
func openPhase(c *Change, rest bool) string {
	switch {
	case !rest:
		return string(c.Phase)
	case c.Phase == PhaseWorking:
		return "open, thread settled"
	}
	return string(c.Phase) + ", thread settled"
}

// heldWork is what a change at rest holds, from its pushed and clean: "4
// commits not pushed", "pushed, not merged", or nothing when git was not
// read.
func heldWork(c *Change) []string {
	var out []string
	pushed, clean := condition(c, CondPushed), condition(c, CondClean)
	for _, k := range []*Condition{clean, pushed} {
		if k != nil && k.Status == CondPending && k.Reason != "" {
			out = append(out, k.Reason)
		}
	}
	if len(out) == 0 && !c.HasForgeItem() && pushed != nil && pushed.Status == CondOK {
		out = append(out, "pushed, not merged")
	}
	return out
}
