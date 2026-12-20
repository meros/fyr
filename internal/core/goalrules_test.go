package core

import (
	"errors"
	"slices"
	"testing"
	"time"
)

var ruleOn = goalNow.Add(-time.Hour)

func ruledGoal(set func(g *Goal)) *Goal {
	on := ruleOn
	g := &Goal{ID: "goal_1", Title: "Fast start", Lead: "lead", Threads: []string{"lead", "t1"}, Points: []GoalPoint{}, CreatedAt: ruleOn.Add(-time.Hour),
		Rules: GoalRules{Settle: &on, Restart: &on, Hold: &on}}
	if set != nil {
		set(g)
	}
	return g
}

func reduceIn(t *testing.T, g *Goal, th *Thread, in Input, now time.Time) (*Thread, Result) {
	t.Helper()
	in.Thread = th.ID
	nt, _, res, err := ReduceIn(Env{Goal: g}, th, nil, in, now)
	if err != nil {
		t.Fatalf("%s: %v", in.Kind, err)
	}
	return nt, res
}

func saidEvent(res Result, typ string) bool {
	return slices.ContainsFunc(res.Events, func(e Event) bool { return e.Type == typ })
}

var doneAsk = Input{Source: FromAgent, Kind: KindSettleRequest, Args: Args{"why": "done"}}
var runDone = Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{Data: map[string]any{}}}

// V0.goal-rules: only the owner turns a rule on or off; a finished goal has
// none, and a reopened one starts with none.
func TestGoalRuleIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	gs := map[string]*Goal{"goal_1": ruledGoal(func(g *Goal) { g.Rules = GoalRules{} })}
	set := func(src Source, args Args) (*Goal, error) {
		args["id"] = "goal_1"
		w, _, err := ReduceGoal(gs, GoalEnv{}, nil, Input{Source: src, Kind: KindGoalRule, Args: args}, goalNow)
		return w["goal_1"], err
	}
	for _, rule := range []string{GoalRuleSettle, GoalRuleRestart, GoalRuleHold} {
		for _, src := range []Source{FromAgent, Observer(ObsHost), FromEffect("fx_1"), Source("rule:x")} {
			for _, on := range []bool{true, false} {
				g, err := set(src, Args{"rule": rule, "on": on})
				var rej *Rejection
				if g != nil || !errors.As(err, &rej) || rej.Code != RejectRights {
					t.Fatalf("%s from %s: %+v %v", rule, src, g, err)
				}
			}
		}
		g, err := set(FromOwner, Args{"rule": rule, "on": true})
		if err != nil || g == nil || *g.Rules.at(rule) == nil || !(*g.Rules.at(rule)).Equal(goalNow) {
			t.Fatalf("%s: %+v %v", rule, g, err)
		}
	}
	for _, by := range []string{ByAgent, ByObserved, ByRule} {
		if CanWrite(FieldGoalRule, by, "", "this goal") == nil {
			t.Fatalf("%s may write a rule", by)
		}
	}
	for _, a := range []Args{{"rule": "merge", "on": true}, {"rule": "settle"}, {"rule": "settle", "on": "yes"}} {
		if _, err := set(FromOwner, a); err == nil {
			t.Fatalf("took %v", a)
		}
	}
	// No other kind an agent may send changes the rules.
	gs["goal_1"] = ruledGoal(nil)
	for _, k := range []string{KindGoalUpdate, KindGoalPoints, KindGoalLink} {
		w, _, _ := ReduceGoal(gs, GoalEnv{}, nil, Input{Source: FromAgent, Kind: k, Args: Args{"id": "goal_1", "title": "x", "rule": "settle", "on": false,
			"rules": map[string]any{}, "points": []any{map[string]any{"text": "a"}}, "point": "p1", "thread": "t1"}}, goalNow)
		if g := w["goal_1"]; g != nil && g.Rules != gs["goal_1"].Rules {
			t.Fatalf("%s changed the rules", k)
		}
	}
	w, _, err := ReduceGoal(gs, GoalEnv{}, nil, Input{Source: FromOwner, Kind: KindGoalFinish, Args: Args{"id": "goal_1"}}, goalNow)
	if err != nil || w["goal_1"].Rules != (GoalRules{}) {
		t.Fatalf("finished: %+v %v", w["goal_1"], err)
	}
	gs = w
	if _, err := set(FromOwner, Args{"rule": "settle", "on": true}); err == nil {
		t.Fatal("a finished goal took a rule")
	}
}

// V0.goal-rules: the settle rule fires on the agent's own settle_request and
// only when nothing is left.
func TestGoalSettleRule(t *testing.T) {
	t.Parallel()
	pin := goalNow
	for _, c := range []struct {
		name string
		goal func(g *Goal)
		set  func(th *Thread)
		want bool
	}{
		{name: "nothing left", want: true},
		{name: "unmerged work without a PR", set: func(th *Thread) { th.Changes = []Change{{ID: "c", Kind: KindCode, Phase: PhaseWorking, Branch: "x"}} }, want: true},
		{name: "rule off", goal: func(g *Goal) { g.Rules.Settle = nil }},
		{name: "the lead", goal: func(g *Goal) { g.Lead = "t1" }},
		{name: "not a member", goal: func(g *Goal) { g.Threads = []string{"lead"} }},
		{name: "finished goal", goal: func(g *Goal) { g.FinishedAt = &pin }},
		{name: "a question", set: question},
		{name: "an open PR", set: func(th *Thread) { th.Changes = []Change{prChange("c", PhaseReview, PROpen)} }},
		{name: "a background task", set: func(th *Thread) {
			th.Tasks = []Task{{ID: "b", Status: TaskRunning, Background: true}}
		}},
		{name: "pinned", set: func(th *Thread) { th.PinnedAt = &pin }},
		{name: "an unread message", set: func(th *Thread) { th.Outbox = []OutMsg{{ID: "m", State: "sent"}} }},
		{name: "a failure", set: func(th *Thread) { th.Failure = &Failure{Class: "error", Message: "x", At: goalNow} }},
	} {
		g, th := ruledGoal(c.goal), &Thread{ID: "t1", ActivityAt: goalNow}
		if c.set != nil {
			c.set(th)
		}
		nt, res := reduceIn(t, g, th, doneAsk, goalNow)
		if got := nt.Settle.At != nil; got != c.want || saidEvent(res, EventGoalSettled) != c.want || (len(nt.GoalActs) == 1) != c.want {
			t.Errorf("%s: settled %v, acts %v, events %v", c.name, got, nt.GoalActs, res.Events)
		}
		if !c.want && nt.SettleAsk == nil {
			t.Errorf("%s: the owner gets no chip", c.name)
		}
	}
}

// V0.goal-rules: it waits for the run and stops with the switch; an ask that
// waited before the rule, or lost it, stays the owner's.
func TestGoalSettleRuleWaitsAndStops(t *testing.T) {
	t.Parallel()
	later := goalNow.Add(time.Minute)
	th := &Thread{ID: "t1", Conversation: Conversation{Running: true, RunStartedAt: &ruleOn}}
	asked, res := reduceIn(t, ruledGoal(nil), th, doneAsk, goalNow)
	if asked.Settle.At != nil || res.Reply != SettleAskAuto {
		t.Fatalf("settled a live run: %v %v", asked.Settle.At, res.Reply)
	}
	if nt, _ := reduceIn(t, ruledGoal(nil), asked, runDone, later); nt.Settle.At == nil {
		t.Fatal("not settled at the run's end")
	}
	off := ruledGoal(func(g *Goal) { g.Rules.Settle = nil })
	nt, _ := reduceIn(t, off, asked, runDone, later)
	if nt.Settle.At != nil || nt.SettleAsk == nil {
		t.Fatal("settled after the rule went off")
	}
	clock := Input{Source: Observer(ObsHost), Kind: KindClock}
	if nt, _ = reduceIn(t, ruledGoal(nil), nt, clock, later); nt.Settle.At != nil {
		t.Fatal("the rule took an ask back it had lost")
	}
	// Turned on after the ask.
	nt, _ = reduceIn(t, off, &Thread{ID: "t1"}, doneAsk, goalNow)
	if nt, _ = reduceIn(t, ruledGoal(nil), nt, clock, later); nt.Settle.At != nil {
		t.Fatal("settled what already waited")
	}
	// Out of any goal nothing changed: the chip.
	if nt, res = reduceIn(t, nil, &Thread{ID: "t1"}, doneAsk, goalNow); nt.Settle.At != nil || res.Reply != SettleAskShown {
		t.Fatal("settled outside a goal")
	}
}

// V0.goal-rules: the restart rule takes a dead process or Fyr's restart,
// once, and nothing else.
func TestGoalRestartRule(t *testing.T) {
	t.Parallel()
	started := goalNow.Add(-10 * time.Minute)
	lostNow := goalNow.Add(-time.Second)
	lost := func(msg string) Input {
		return Input{Source: Observer(ObsProcess), Kind: KindProcessLost, Args: msg}
	}
	const killed = "The agent process exited during the run: signal: killed"
	reboot := Input{Source: Observer(ObsHost), Kind: KindHostRestarted, Args: RestartArgs{}}
	fail := func(class string) Input {
		return Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{Failure: &Failure{Class: class, Message: "x"}, Data: map[string]any{}}}
	}
	for _, c := range []struct {
		name string
		goal func(g *Goal)
		set  func(th *Thread)
		in   Input
		want bool
	}{
		{name: "killed", in: lost(killed), want: true},
		{name: "reboot", in: reboot, want: true},
		{name: "the lead too", goal: func(g *Goal) { g.Lead = "t1" }, in: reboot, want: true},
		{name: "rule off", goal: func(g *Goal) { g.Rules.Restart = nil }, in: lost(killed)},
		{name: "not a member", goal: func(g *Goal) { g.Threads = []string{"lead"} }, in: reboot},
		{name: "second time", set: func(th *Thread) { th.GoalRestarted = true }, in: lost(killed)},
		{name: "sign-in", in: lost("The agent process exited during the run: exit status 1: OAuth token expired")},
		{name: "quota", in: lost("The agent process exited during the run: exit status 1: usage limit reached")},
		{name: "the agent's error", in: fail("error")},
		{name: "auth", in: fail("auth")},
		{name: "quota class", in: fail(ClassQuota)},
		{name: "could not start", in: Input{Source: Observer(ObsProcess), Kind: KindSendFailed, Args: SendFailedArgs{Message: "Could not start the agent"}}},
		{name: "a question is open", set: question, in: lost(killed)},
		{name: "settled", set: func(th *Thread) { th.Settle.At = &started }, in: lost(killed)},
		{name: "a message was lost", set: func(th *Thread) { th.MessageLostAt = &lostNow }, in: lost(killed)},
		{name: "a message lost before this run", set: func(th *Thread) { th.MessageLostAt = &ruleOn }, in: lost(killed), want: true},
		{name: "a message unread at the reboot", set: func(th *Thread) { th.Outbox = []OutMsg{{ID: "m", State: "queued"}} }, in: reboot},
		{name: "the owner pressed Stop", in: Input{Source: Observer(ObsProcess), Kind: KindProcessLost, Args: ProcessLostArgs{Message: killed, ByOwner: true}}},
		{name: "its account is out of quota", set: func(th *Thread) {
			th.QuotaOut = &QuotaOut{Until: goalNow.Add(3 * time.Hour)}
		}, in: lost(killed)},
		{name: "no session", set: func(th *Thread) { th.SessionID = "" }, in: reboot},
		{name: "no run", set: func(th *Thread) { th.Running = false }, in: lost(killed)},
	} {
		g := ruledGoal(c.goal)
		th := &Thread{ID: "t1", SessionID: "s", Conversation: Conversation{Running: true, RunStartedAt: &started}}
		if c.set != nil {
			c.set(th)
		}
		nt, res := reduceIn(t, g, th, c.in, goalNow)
		got := saidEvent(res, EventGoalRestarted)
		if got != c.want || (c.want && (nt.Failure != nil || nt.Starting == nil || !nt.GoalRestarted || len(nt.GoalActs) != 1)) {
			t.Errorf("%s: restarted %v, %+v", c.name, got, nt.Conversation)
		}
		if c.want && !slices.ContainsFunc(res.Effects, func(e Effect) bool { return e.Kind == EffectFeed }) {
			t.Errorf("%s: nothing wakes the agent: %+v", c.name, res.Effects)
		}
		if c.name == "killed" {
			// It stops again: the card. The owner's message makes it once again.
			run, _ := reduceIn(t, g, nt, Input{Source: Observer(ObsProcess), Kind: KindRunStarted, Args: RunStartedArgs{Prompted: true}}, goalNow.Add(time.Second))
			again, res := reduceIn(t, g, run, lost(killed), goalNow.Add(time.Minute))
			if again.Failure == nil || saidEvent(res, EventGoalRestarted) {
				t.Fatal("restarted twice")
			}
			nudged, _ := reduceIn(t, g, again, Input{Source: FromAgent, From: "lead", Kind: "thread.send", Args: Args{"text": "go on"}}, goalNow.Add(2*time.Minute))
			if !nudged.GoalRestarted {
				t.Fatal("another agent's message allowed a second restart")
			}
			sent, _ := reduceIn(t, g, again, Input{Source: FromOwner, Kind: "thread.send", Args: Args{"text": "go on"}}, goalNow.Add(2*time.Minute))
			if sent.GoalRestarted {
				t.Fatal("the owner's message did not reset it")
			}
		}
	}
}

// V0.goal-rules: a host that stops leaves the restart to its next start, and
// only while the rule covers the stop.
func TestGoalRestartAfterTheHostStopped(t *testing.T) {
	t.Parallel()
	th := &Thread{ID: "t1", SessionID: "s", Conversation: Conversation{Running: true, RunStartedAt: &ruleOn}}
	stop := Input{Source: Observer(ObsProcess), Kind: KindProcessLost, Args: ProcessLostArgs{Message: "The agent process exited during the run", HostStopping: true}}
	boot := Input{Source: Observer(ObsHost), Kind: KindHostRestarted, Args: RestartArgs{}}
	down, res := reduceIn(t, ruledGoal(nil), th, stop, goalNow)
	if saidEvent(res, EventGoalRestarted) || down.Failure == nil || !down.Failure.HostStop || down.GoalRestarted || len(down.GoalActs) != 0 {
		t.Fatalf("%+v", down.Conversation)
	}
	later := goalNow.Add(time.Minute)
	if up, res := reduceIn(t, ruledGoal(nil), down, boot, later); !saidEvent(res, EventGoalRestarted) || up.Starting == nil {
		t.Fatalf("%+v", up.Conversation)
	}
	after := ruledGoal(func(g *Goal) { g.Rules.Restart = &later })
	if up, _ := reduceIn(t, after, down, boot, later); up.Failure == nil {
		t.Fatal("restarted what already waited")
	}
	if down, _ = reduceIn(t, nil, th, stop, goalNow); down.Failure.HostStop {
		t.Fatal("marked without the rule")
	}
}

// V0.goal-rules: a merged change is done before its deploy ends; a failed
// one is still production down, until the owner marks it done.
func TestProductionDownAfterTheMerge(t *testing.T) {
	t.Parallel()
	c := prChange("c", PhaseLanded, PRMerged)
	c.Done = &DoneMark{At: goalNow, By: ByObserved, Reason: "merged"}
	c.Conditions = []Condition{{Type: CondDeploy, Status: CondFail, Source: ByObserved, At: goalNow}}
	if !c.ProductionDown() {
		t.Fatal("silent")
	}
	c.Done.Reason = DoneByOwner
	if c.ProductionDown() {
		t.Fatal("down after the owner's Done")
	}
}

// V0.goal-rules: the view says what was done and whether the goal stands still.
func TestGoalViewActsAndStill(t *testing.T) {
	t.Parallel()
	settled := goalNow.Add(-time.Minute)
	act := func(th *Thread) {
		th.Settle.At = &settled
		th.GoalActs = []GoalAct{{"goal_1", GoalRuleRestart, ruleOn}, {"goal_0", GoalRuleSettle, ruleOn}, {"goal_1", GoalRuleSettle, settled}}
	}
	v := ViewGoal(ruledGoal(nil), goalEnv(goalThread("lead", nil), goalThread("t1", act)))
	if len(v.Acts) != 2 || v.Acts[0] != (GoalActView{"t1", GoalRuleSettle, settled, true}) || v.Acts[1].Undo || v.Still != "" {
		t.Fatalf("%+v still %q", v.Acts, v.Still)
	}
	run := func(th *Thread) { th.Running = true }
	for _, c := range []struct {
		name     string
		lead, t1 func(*Thread)
		want     string
	}{
		{"one waits, nothing moves", nil, question, "t1"},
		{"one waits, one moves", run, question, ""},
		{"the one that waits runs", nil, func(th *Thread) { question(th); run(th) }, ""},
		{"nothing waits", nil, nil, ""},
	} {
		if got := ViewGoal(ruledGoal(nil), goalEnv(goalThread("lead", c.lead), goalThread("t1", c.t1))).Still; got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if s := SlimThread(&Thread{ID: "t1", GoalActs: []GoalAct{{Goal: "goal_1"}}}); len(s.GoalActs) != 1 {
		t.Fatal("a cold thread forgot its acts")
	}
}
