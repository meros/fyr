package core

import (
	"testing"
	"time"
)

// SPEC 7.4, V0.settle-keeps-wake: a wake-up (a watch on a time or a quota
// reset, then notify) stays armed while the thread is settled. When it
// fires, the thread is no longer settled and its agent gets the note.
func TestSettledThreadKeepsItsWake(t *testing.T) {
	t.Parallel()
	for name, w := range map[string]When{
		"at":    {Kind: WhenAt},
		"quota": {Kind: WhenQuota, Provider: "claude", Window: "7 d"},
	} {
		t.Run(name, func(t *testing.T) {
			th, v := &Thread{ID: "t_1", Title: "x"}, &View{}
			at := ct0.Add(20 * time.Hour)
			w.At = &at
			step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", Then: "notify", When: w, Note: "check the release"}}, ct0)
			step(t, th, v, Input{Source: FromOwner, Kind: "thread.settle", Args: Args{"now": true}}, ct0)
			if th.Settle.At == nil {
				t.Fatal("not settled")
			}
			r := FindRule(th, "w_1")
			if r == nil || r.Status != RuleArmed || len(r.SuspendedBy) != 0 {
				t.Fatalf("the wake was suspended by settle: %+v", r)
			}
			if ws := Wakes(th); len(ws) != 1 || ws[0].Rule != "w_1" {
				t.Fatalf("the settled thread shows no wake: %+v", ws)
			}
			if at := NextCheck(th, v, ct0); at == nil || !at.Equal(*w.At) {
				t.Fatalf("the clock does not wake at the wake-up: %v", at)
			}
			res := step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, *w.At)
			if fired(res, "w_1") != 1 {
				t.Fatalf("the wake did not fire: %+v", res.Events)
			}
			if th.Settle.At != nil {
				t.Fatal("the thread stayed settled after its wake fired")
			}
			if n := queued(t, th, "rule:w_1"); n.Urgency != Wake || n.What != "Your watch w_1 fired: check the release." || !wakes(res) {
				t.Fatalf("the agent was not woken with the note: %+v wakes=%v", n, wakes(res))
			}
		})
	}
}

// V0.settle-keeps-wake: archive still suspends a wake-up, and a watch on a
// change still waits while the thread is settled.
func TestArchiveStillSuspendsWake(t *testing.T) {
	t.Parallel()
	th, v := &Thread{ID: "t_1"}, &View{}
	at := ct0.Add(20 * time.Hour)
	c, _, _ := OpenChange(th, ChangeOpen{Key: "k"}, ByAgent, ct0)
	step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_at", Then: "notify", When: When{Kind: WhenAt, At: &at}}}, ct0)
	step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_chg", Then: "notify", When: When{Kind: WhenReached, Change: c.ID, Phase: PhaseReview}}}, ct0)
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.settle", Args: Args{"now": true}}, ct0)
	if r := FindRule(th, "w_chg"); r == nil || r.Status != RuleSuspended {
		t.Fatalf("a watch on a change is not suspended while settled: %+v", r)
	}
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.archive"}, ct0)
	if r := FindRule(th, "w_at"); r == nil || r.Status != RuleSuspended {
		t.Fatalf("archive did not suspend the wake: %+v", r)
	}
	if res := step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, at); fired(res, "w_at") != 0 {
		t.Fatal("an archived thread's wake fired")
	}
}

// V0.settle-keeps-wake: a wake-up SettleWakeAhead or more ahead does not
// keep the work going on, so "settle when done" (settle_request) settles the
// thread; a nearer one still does.
func TestFarWakeIsNotWorkGoingOn(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ahead  time.Duration
		settle bool
	}{
		"far":  {SettleWakeAhead, true},
		"near": {SettleWakeAhead - time.Minute, false},
	} {
		t.Run(name, func(t *testing.T) {
			// A delivery settles by itself on a project that settles (V0.delivered).
			th, v := &Thread{ID: "t_1", Changes: []Change{{ID: "c_1", Kind: KindCode, Phase: PhaseLanded, PR: &PR{State: PRMerged}, Done: &DoneMark{At: ct0, By: ByObserved, Reason: "merged"}}}}, &View{}
			at := ct0.Add(c.ahead)
			step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", Then: "notify", When: When{Kind: WhenAt, At: &at}}}, ct0)
			if WorkDoneAt(th, ct0) != c.settle {
				t.Fatalf("WorkDoneAt = %v", !c.settle)
			}
			step(t, th, v, Input{Source: FromAgent, Kind: KindSettleRequest, Args: Args{"why": "done", "kind": "merged", "auto": true}}, ct0)
			if (th.Settle.At != nil) != c.settle {
				t.Fatalf("settled = %v", th.Settle.At != nil)
			}
			if c.settle && FindRule(th, "w_1") == nil {
				t.Fatal("settling dropped the wake")
			}
		})
	}
}
