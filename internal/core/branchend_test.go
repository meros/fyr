package core

import (
	"testing"
	"time"
)

// a change the owner marked done is not listed
// open, though its phase stays working (V0.landed-by-proof).
func TestListedOpenSkipsOwnerDone(t *testing.T) {
	c := &Change{ID: "c1", Kind: KindCode, Phase: PhaseWorking}
	if !ListedOpen(c) {
		t.Fatal("a working change is not open")
	}
	c.Done = &DoneMark{At: time.Now(), By: ByOwner, Reason: DoneByOwner}
	if ListedOpen(c) {
		t.Fatal("a change the owner marked done is listed open")
	}
}

// the branch end of a thread's own change lands it on
// a proven merge in any thread, abandons it on a gone branch only in a
// settled thread, and leaves alone a change with a PR or one that follows
// a record in flight.
func TestBranchEndedReduce(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	mk := func(settled bool) *Thread {
		th := &Thread{ID: "t1", ActivityAt: now.Add(-time.Hour), Changes: []Change{{ID: "c1", Kind: KindCode, Branch: "b", Phase: PhaseWorking, PhaseBy: ByAgent,
			Conditions: []Condition{{Type: CondPushed, Status: CondPending, Source: ByObserved}}}}}
		if settled {
			th.Settle.At = &now
		}
		return th
	}
	run := func(th *Thread, merged bool) *Change {
		t.Helper()
		if _, err := reduceBranchEnded(Rec{T: th}, Input{Source: Observer(ObsGit), Kind: KindChangeBranchEnded, Args: BranchEnd{Change: "c1", Merged: merged}}, now); err != nil {
			t.Fatal(err)
		}
		return &th.Changes[0]
	}
	if c := run(mk(false), false); c.Phase != PhaseWorking {
		t.Fatalf("live thread, gone branch: %s", c.Phase)
	}
	th := mk(false)
	if c := run(th, true); c.Phase != PhaseLanded || c.PhaseBy != ByObserved || len(c.Conditions) != 0 || !th.ActivityAt.Equal(now.Add(-time.Hour)) {
		t.Fatalf("live thread, proven merge: %+v activity %v", c, th.ActivityAt)
	}
	if c := run(mk(true), false); c.Phase != PhaseAbandoned || c.PhaseBy != ByObserved {
		t.Fatalf("settled thread, gone branch: %s by %s", c.Phase, c.PhaseBy)
	}
	th = mk(true)
	th.Changes[0].PR = &PR{URL: "https://github.com/acme/app/pull/1", State: PROpen}
	if c := run(th, true); c.Phase != PhaseWorking {
		t.Fatalf("a change with a PR: %s", c.Phase)
	}
	th = mk(true)
	th.Changes[0].Observed = "c_rec"
	th.Refs = []Ref{{ID: "c_rec", Branch: "b"}}
	if c := run(th, true); c.Phase != PhaseWorking {
		t.Fatalf("a change that follows a record in flight: %s", c.Phase)
	}
}

// a change left open in a settled thread does not read as work going on
// (V0.settled-open-changes): its line says that the thread is settled and
// what the change holds. A live thread's line stays as it was.
func TestChangeLineOfSettledThread(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t1", ActivityAt: now.Add(-time.Hour), Changes: []Change{{ID: "c1", Kind: KindCode, Branch: "b", Title: "Fix", Phase: PhaseWorking, UpdatedAt: now.Add(-time.Hour)}}}
	c := &th.Changes[0]
	hold := func(h BranchHeld) {
		t.Helper()
		if _, err := reduceBranchHeld(Rec{T: th}, Input{Source: Observer(ObsGit), Kind: KindChangeBranchHeld, Args: h}, now); err != nil {
			t.Fatal(err)
		}
	}
	hold(BranchHeld{Change: "c1", Left: BranchLeft{Dirty: 5}})
	if len(c.Conditions) != 0 {
		t.Fatalf("a live thread's change took the pass's facts: %+v", c.Conditions)
	}
	if got := ChangeLine(th, c); got != `c1 · "Fix" · working` {
		t.Fatalf("live: %s", got)
	}
	th.Settle.At = &now
	if got := ChangeLine(th, c); got != `c1 · "Fix" · open, thread settled` {
		t.Fatalf("settled, nothing read: %s", got)
	}
	hold(BranchHeld{Change: "c1", Left: BranchLeft{Dirty: 5}})
	if got := ChangeLine(th, c); got != `c1 · "Fix" · open, thread settled · 5 files changed, not committed` {
		t.Fatalf("settled, changed files: %s", got)
	}
	hold(BranchHeld{Change: "c1", Left: BranchLeft{Ahead: 4, Unpushed: 4}})
	if got := ChangeLine(th, c); got != `c1 · "Fix" · open, thread settled · 4 commits not pushed` {
		t.Fatalf("settled, commits: %s", got)
	}
	hold(BranchHeld{Change: "c1", Left: BranchLeft{Ahead: 4}})
	if got := ChangeLine(th, c); got != `c1 · "Fix" · open, thread settled · pushed, not merged` {
		t.Fatalf("settled, pushed: %s", got)
	}
	// Facts read later are no news.
	if !th.ActivityAt.Equal(now.Add(-time.Hour)) || !c.UpdatedAt.Equal(now.Add(-time.Hour)) || c.TouchedAt != nil {
		t.Fatalf("moved: activity %v change %v touched %v", th.ActivityAt, c.UpdatedAt, c.TouchedAt)
	}
	// Once the thread works again, they are old: a clear drops them.
	th.Settle.At = nil
	hold(BranchHeld{Change: "c1", Clear: true})
	if len(c.Conditions) != 0 {
		t.Fatalf("cleared: %+v", c.Conditions)
	}
}
