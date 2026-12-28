package core

import (
	"strings"
	"testing"
)

func holdIn(src Source, from, kind string) Input {
	return Input{Source: src, From: from, Kind: kind, Args: Args{"why": "one thread at a time", "fromTitle": "Lead"}}
}

func mustReduce(t *testing.T, th *Thread, v *View, in Input, min int) (*Thread, *View, Result) {
	t.Helper()
	after, v2, res, err := Reduce(th, v, in, at(min))
	if err != nil {
		t.Fatalf("%s: %v", in.Kind, err)
	}
	if vs := CheckTransition(th, v, after, v2, in, res, at(min), nil); len(vs) > 0 {
		t.Fatalf("%s: %+v", in.Kind, vs)
	}
	return after, v2, res
}

// a thread on hold waits in Moving, whatever armed a
// settle before: "settle when done", the agent's delivery and a bulk settle
// leave it alone.
func TestHoldKeepsAThreadFromSettling(t *testing.T) {
	t.Parallel()
	v := &View{User: Owner, Entity: "t1", SeenAt: at(1)}
	th := &Thread{ID: "t1", ActivityAt: at(1)}
	th.Running = true
	SettleWhenDone(th, ByAgent, at(1))
	th, v, _ = mustReduce(t, th, v, holdIn(FromAgent, "t_lead", KindHold), 2)
	th, v, _ = mustReduce(t, th, v, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, 3)
	if th.Settle.At != nil {
		t.Fatal("settle when done took a thread on hold")
	}
	a := Compute(th, v, at(4))
	if a.Section != WorkingSec || a.State != Waiting || a.Group != GroupHold || a.Kind != ClaimHold || a.Reason != "On hold by Lead: one thread at a time" {
		t.Fatalf("%+v", a)
	}
	if _, _, _, err := Reduce(th, v, Input{Source: FromOwner, Kind: "thread.settle", Args: Args{"now": true}}, at(4)); err == nil {
		t.Fatal("a bulk settle took a thread on hold")
	}
	if _, _, _, err := Reduce(th, v, Input{Source: FromAgent, Kind: KindSettleRequest, Args: Args{"kind": "answered"}}, at(4)); err == nil || !strings.Contains(err.Error(), "on hold") {
		t.Fatalf("settle_request: %v", err)
	}
	// The owner's own Settle is their word, and ends the hold.
	s, _, _ := mustReduce(t, th, v, Input{Source: FromOwner, Kind: "thread.settle"}, 5)
	if s.Settle.At == nil || s.Hold != nil {
		t.Fatalf("settle=%v hold=%v", s.Settle.At, s.Hold)
	}
	// Resumed, the rule is armed again.
	r, _, _ := mustReduce(t, th, v, holdIn(FromAgent, "t_lead", KindResume), 5)
	if r.Hold != nil || len(FindRule(r, settleDoneRule).SuspendedBy) != 0 {
		t.Fatalf("resumed: %+v %+v", r.Hold, r.Rules)
	}
}

// who ends a hold. The owner always; an agent never the
// owner's, nor another thread's hold on itself. The owner's message is a go;
// another thread's is not.
func TestWhoEndsAHold(t *testing.T) {
	t.Parallel()
	fresh := func(src Source, from string) *Thread {
		th, _, _ := mustReduce(t, &Thread{ID: "t1"}, &View{User: Owner, Entity: "t1"}, holdIn(src, from, KindHold), 1)
		return th
	}
	resume := func(th *Thread, src Source, from string) error {
		_, _, _, err := Reduce(th, nil, holdIn(src, from, KindResume), at(2))
		return err
	}
	for _, c := range []struct {
		name        string
		by, end     Source
		byID, endID string
		ok          bool
	}{
		{"the owner ends a lead's", FromAgent, FromOwner, "t_lead", "", true},
		{"the lead ends its own", FromAgent, FromAgent, "t_lead", "t_lead", true},
		{"a thread ends the hold it put on itself", FromAgent, FromAgent, "t1", "t1", true},
		{"a thread cannot end the lead's", FromAgent, FromAgent, "t_lead", "t1", false},
		{"a lead cannot end the owner's", FromOwner, FromAgent, "", "t_lead", false},
	} {
		if err := resume(fresh(c.by, c.byID), c.end, c.endID); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	send := func(in Input) *Thread {
		in.Kind, in.Args = "thread.send", Args{"text": "status?"}
		th, _, _ := mustReduce(t, fresh(FromAgent, "t_lead"), &View{User: Owner, Entity: "t1"}, in, 2)
		return th
	}
	if th := send(Input{Source: FromAgent, From: "t_lead"}); th.Hold == nil {
		t.Error("another thread's message ended the hold")
	}
	if th := send(Input{Source: FromOwner}); th.Hold == nil {
		t.Error("Fyr's own message ended the hold")
	}
	if th := send(Input{Source: FromOwner, Actor: "device:d1"}); th.Hold != nil {
		t.Error("the owner's message did not end the hold")
	}
}

// a settled thread put on hold comes back with no turn.
func TestHoldBringsBackASettledThread(t *testing.T) {
	t.Parallel()
	th := &Thread{ID: "t1", Settle: Settle{At: ptr(at(0))}}
	th, _, res := mustReduce(t, th, &View{User: Owner, Entity: "t1"}, holdIn(FromAgent, "t_lead", KindHold), 1)
	if th.Settle.At != nil || th.Hold == nil || wakes(res) {
		t.Fatalf("settle=%v hold=%v wakes=%v", th.Settle.At, th.Hold, wakes(res))
	}
}

func TestHoldReach(t *testing.T) {
	t.Parallel()
	g := &Goal{Threads: []string{"t_lead", "t1"}}
	for _, c := range []struct {
		t    Thread
		g    *Goal
		from string
		ok   bool
	}{
		{Thread{ID: "t1"}, nil, "t1", true},
		{Thread{ID: "t1", Parent: "t_p"}, nil, "t_p", true},
		{Thread{ID: "t1"}, g, "t_lead", true},
		{Thread{ID: "t2"}, g, "t_lead", false},
		{Thread{ID: "t1"}, nil, "", false},
	} {
		if got := HoldReach(&c.t, c.g, c.from); (got == "") != c.ok {
			t.Errorf("%s by %s: %q", c.t.ID, c.from, got)
		}
	}
}

// Finished needs the agent's word. An auto delivery that
// waits for the owner to read it is finished; a run that just ended stopped.
func TestFinishedNeedsADelivery(t *testing.T) {
	t.Parallel()
	v := &View{User: Owner, Entity: "t1"}
	th := &Thread{ID: "t1", ActivityAt: at(1)}
	if a := Compute(th, v, at(2)); a.State != Done || a.Group != GroupStopped {
		t.Fatalf("no word: %+v", a)
	}
	in := Input{Source: FromAgent, Kind: KindSettleRequest, Args: Args{"kind": "answered", "auto": true}}
	th, v, _ = mustReduce(t, th, v, in, 2)
	if a := Compute(th, v, at(2)); a.State != Done || a.Section != SeenSec || a.Group != "" {
		t.Fatalf("delivered: %+v", a)
	}
}

// an agent another thread wrote to is asked once what it
// waits for; one that said so, or that the owner wrote to, is not.
func TestStopAskOnce(t *testing.T) {
	t.Parallel()
	end := func(th *Thread) (*Thread, bool) {
		th.Running = true
		th, _, res := mustReduce(t, th, &View{User: Owner, Entity: "t1"}, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, 2)
		for _, e := range res.Events {
			if e.Type == EventStopAsk {
				return th, true
			}
		}
		return th, false
	}
	th, asked := end(&Thread{ID: "t1", AskedByAgent: true})
	if !asked {
		t.Fatal("not asked")
	}
	if _, again := end(th); again {
		t.Fatal("asked twice")
	}
	if _, asked := end(&Thread{ID: "t1"}); asked {
		t.Fatal("asked while the owner reads")
	}
	if _, asked := end(&Thread{ID: "t1", AskedByAgent: true, Hold: &Hold{At: at(1), By: ByAgent}}); asked {
		t.Fatal("asked a thread on hold")
	}
}

// V0.multi-repo-hygiene: stop.ask is suppressed for the lead of an open
// multi-thread goal and for a member of an open goal asked by another thread
// that holds an unpushed local branch, while Claims(t) stays pure over one Thread.
func TestStopAskGuardForGoalsAndLocalBranches(t *testing.T) {
	t.Parallel()
	endWithGoal := func(th *Thread, g *Goal) bool {
		th.Running = true
		after, _, res, err := ReduceIn(Env{Goal: g}, th, &View{User: Owner, Entity: th.ID},
			Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, at(2))
		if err != nil {
			t.Fatalf("ReduceIn: %v", err)
		}
		asked := false
		for _, e := range res.Events {
			if e.Type == EventStopAsk {
				asked = true
			}
		}
		if !asked && len(Claims(after, at(2), nil)) != 0 {
			t.Fatalf("Claims(t) should stay pure and empty on suppressed thread, got %+v", Claims(after, at(2), nil))
		}
		return asked
	}

	openMulti := &Goal{ID: "goal_1", Lead: "t_lead", Threads: []string{"t_lead", "t_w1"}}
	openSingle := &Goal{ID: "goal_2", Lead: "t_lead", Threads: []string{"t_lead"}}
	fin := at(1)
	finishedMulti := &Goal{ID: "goal_3", Lead: "t_lead", Threads: []string{"t_lead", "t_w1"}, FinishedAt: &fin}

	// Lead of an open goal with >1 thread: suppressed.
	if endWithGoal(&Thread{ID: "t_lead", AskedByAgent: true}, openMulti) {
		t.Fatal("asked the lead of an open multi-thread goal")
	}
	// Lead of a single-thread goal: still asked.
	if !endWithGoal(&Thread{ID: "t_lead", AskedByAgent: true}, openSingle) {
		t.Fatal("suppressed lead of a single-thread goal")
	}
	// Lead of a finished goal: still asked.
	if !endWithGoal(&Thread{ID: "t_lead", AskedByAgent: true}, finishedMulti) {
		t.Fatal("suppressed lead of a finished goal")
	}

	// Worker in an open goal with an open local branch (openBranch): suppressed.
	workerOpenBranch := &Thread{
		ID: "t_w1", AskedByAgent: true,
		Refs:    []Ref{{ID: "c_rec", Branch: "feat/x"}},
		Changes: []Change{{ID: "c_1", Key: "feat/x", Kind: KindCode, Branch: "feat/x", Phase: PhaseWorking, Observed: "c_rec"}},
	}
	if endWithGoal(workerOpenBranch, openMulti) {
		t.Fatal("asked a goal worker holding an open local branch")
	}

	// Worker in an open goal with a PR plus new unpushed commits (CondPushed pending): suppressed.
	workerUnpushed := &Thread{
		ID: "t_w1", AskedByAgent: true,
		Changes: []Change{{
			ID: "c_1", Key: "feat/x", Kind: KindCode, Branch: "feat/x", Phase: PhaseReview,
			PR:         &PR{URL: "https://github.com/acme/wm/pull/1", State: "OPEN"},
			Conditions: []Condition{{Type: CondPushed, Status: CondPending, Reason: "2 commits not pushed"}},
		}},
	}
	if endWithGoal(workerUnpushed, openMulti) {
		t.Fatal("asked a goal worker with unpushed commits")
	}

	// Worker in an open goal with an unfollowed active branch ref: suppressed.
	workerUnfollowedRef := &Thread{
		ID: "t_w1", AskedByAgent: true,
		Refs: []Ref{{ID: "c_rec", Branch: "feat/x"}},
	}
	if endWithGoal(workerUnfollowedRef, openMulti) {
		t.Fatal("asked a goal worker with an unfollowed active branch ref")
	}

	// Worker in an open goal with NO unpushed local branch: still asked.
	if !endWithGoal(&Thread{ID: "t_w1", AskedByAgent: true}, openMulti) {
		t.Fatal("suppressed a goal worker with no local branch")
	}

	// Standalone thread (no goal) with an open local branch: still asked.
	standalone := &Thread{
		ID: "t_solo", AskedByAgent: true,
		Refs:    []Ref{{ID: "c_rec", Branch: "feat/x"}},
		Changes: []Change{{ID: "c_1", Key: "feat/x", Kind: KindCode, Branch: "feat/x", Phase: PhaseWorking, Observed: "c_rec"}},
	}
	if !endWithGoal(standalone, nil) {
		t.Fatal("suppressed a standalone thread outside any goal")
	}
}
