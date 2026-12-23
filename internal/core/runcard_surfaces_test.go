package core

import (
	"testing"
	"time"
)

// A Run card that waits is the owner's move whatever else the thread does.
func TestRunCardSurfacesOverWork(t *testing.T) {
	t.Parallel()
	now := at(10)
	for name, set := range map[string]func(*Thread){
		"running":  func(x *Thread) { x.Running, x.RunStartedAt = true, &now },
		"starting": func(x *Thread) { x.Starting = &now },
		"tasks":    func(x *Thread) { x.Tasks = []Task{{ID: "k", Status: TaskRunning}} },
		"slot":     func(x *Thread) { x.SlotQueued = true },
		"gate":     func(x *Thread) { x.GateHold = &GateHold{Why: "memory is short"} },
		"frozen":   func(x *Thread) { x.Frozen = &Frozen{Why: "memory is short", Keys: []string{"work"}} },
		"machine":  func(x *Thread) { x.MachineWait = &MachineWait{Since: now, Why: "memory pressure"} },
		"handover": func(x *Thread) { x.Handover = &Handover{To: "other", At: now} },
		"failure":  func(x *Thread) { x.Failure = &Failure{Message: "boom", At: now} },
		"hold":     func(x *Thread) { x.Hold = &Hold{At: now} },
	} {
		th := &Thread{ID: "t", Title: "x"}
		th.Offers = []ActionSpec{{ID: "r1", Request: true, Why: "copy"}}
		set(th)
		v := &View{SeenAt: now}
		if a := Compute(th, v, now); a.Section != NeedsYou || a.Word != "Run" || a.Subject != "copy" {
			t.Errorf("%s hides the Run card: %+v", name, a)
		}
		if why := checkAttentionPlacement(th, v, now, nil); why != "" {
			t.Errorf("%s: %s", name, why)
		}
		th.Offers[0].Optional = true
		if a := Compute(th, v, now); a.Word == "Run" {
			t.Errorf("%s: an optional request is a chip: %+v", name, a)
		}
	}
}

// The goal's one row counts the card of a member that works on.
func TestGoalCountsRunCardOfWorkingMember(t *testing.T) {
	t.Parallel()
	now := at(10)
	threads := map[string]*Thread{"lead": {ID: "lead"}, "sub": {ID: "sub"}}
	for _, x := range threads {
		x.Running, x.RunStartedAt = true, &now
	}
	threads["sub"].Offers = []ActionSpec{{ID: "r1", Request: true, Why: "copy"}}
	g := &Goal{ID: "g", Lead: "lead", Threads: []string{"lead", "sub"}}
	v := ViewGoal(g, GoalEnv{Look: func(id string) *GoalThread {
		return &GoalThread{T: threads[id], Att: Compute(threads[id], &View{SeenAt: now}, now)}
	}})
	if v.Section != NeedsYou || v.Needs.Run != 1 || v.Moving != 1 {
		t.Fatalf("section %s needs %+v moving %d", v.Section, v.Needs, v.Moving)
	}
}

// A Run card asked during a snooze ends it; an older one does not.
func TestNewRunCardEndsSnooze(t *testing.T) {
	t.Parallel()
	th := &Thread{ID: "t", Title: "x", Cwd: "/w"}
	v := &View{}
	Snooze(v, at(20), at(10))
	ask := func(when time.Time) {
		t.Helper()
		var err error
		th, v, _, err = Reduce(th, v, Input{Source: FromAgent, Kind: KindRunRequest, Args: RunRequestArgs{Command: "true", Why: "copy"}}, when)
		if err != nil {
			t.Fatal(err)
		}
	}
	ask(at(9))
	if a := Compute(th, v, at(11)); a.State != Snoozed {
		t.Fatalf("a card from before the snooze: %+v", a)
	}
	ask(at(12))
	if a := Compute(th, v, at(13)); a.Word != "Run" {
		t.Fatalf("a new card: %+v", a)
	}
}
