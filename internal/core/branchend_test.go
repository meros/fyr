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
