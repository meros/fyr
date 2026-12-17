package core

import (
	"strings"
	"testing"
	"time"
)

// V0.settled-overdue-wake: a wake-up whose time passed more than
// SettledWakeLate ago while its thread was settled is dropped, not fired: the
// thread stays settled, the drop is an event, and the agent reads why at its
// next run without being woken.
func TestOverdueWakeOnSettledThreadIsDropped(t *testing.T) {
	t.Parallel()
	th, v := &Thread{ID: "t_1"}, &View{}
	at := ct0.Add(20 * time.Hour)
	step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", Then: "notify", When: When{Kind: WhenAt, At: &at}, Note: "check the release"}}, ct0)
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.settle", Args: Args{"now": true}}, ct0)
	th.Feed.Queue = nil
	// The host was down when it came due and starts 2 h later.
	res := step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, at.Add(2*time.Hour))
	if fired(res, "w_1") != 0 {
		t.Fatalf("an overdue wake fired on a settled thread: %+v", res.Events)
	}
	if th.Settle.At == nil {
		t.Fatal("an overdue wake unsettled the thread")
	}
	if FindRule(th, "w_1") != nil {
		t.Fatal("the overdue wake is still armed")
	}
	if dropped(res, "w_1") != 1 {
		t.Fatalf("no rule.dropped event: %+v", res.Events)
	}
	n := queued(t, th, "rule:w_1")
	if n.Urgency != Next || wakes(res) || !strings.Contains(n.What, "check the release") {
		t.Fatalf("the agent is not told quietly: %+v wakes=%v", n, wakes(res))
	}
}

// V0.settled-overdue-wake: a wake-up late by less than SettledWakeLate (a
// restart, a short sleep) still fires and brings the settled thread back.
func TestLateWakeWithinGraceStillFires(t *testing.T) {
	t.Parallel()
	th, v := &Thread{ID: "t_1"}, &View{}
	at := ct0.Add(20 * time.Hour)
	step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", Then: "notify", When: When{Kind: WhenAt, At: &at}}}, ct0)
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.settle", Args: Args{"now": true}}, ct0)
	res := step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, at.Add(SettledWakeLate-time.Minute))
	if fired(res, "w_1") != 1 || th.Settle.At != nil {
		t.Fatalf("a wake late by less than the grace did not fire: settled=%v %+v", th.Settle.At != nil, res.Events)
	}
}

// V0.settled-overdue-wake: a wake-up suspended by settle under the rule
// before V0.settle-keeps-wake, whose time passed long ago, does not come back
// when the new build starts: it is dropped and the thread stays settled.
func TestLegacySuspendedWakeDoesNotUnsettle(t *testing.T) {
	t.Parallel()
	settled := ct0
	at := ct0.Add(24 * time.Hour)
	th, v := &Thread{ID: "t_1", Settle: Settle{At: &settled}}, &View{}
	th.Rules = []Rule{{ID: "w_old", Purpose: PurposeWatch, CreatedBy: ByAgent, After: AfterDisarm,
		When: When{Kind: WhenAt, At: &at}, Then: Then{Kind: KindRuleNotify, Args: map[string]any{"note": "look again"}},
		Status: RuleSuspended, SuspendedBy: []string{SuspendSettle}, ArmedAt: ct0}}
	res := step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, at.Add(30*24*time.Hour))
	if fired(res, "w_old") != 0 || th.Settle.At == nil {
		t.Fatalf("the old suspended wake fired and unsettled the thread: %+v", res.Events)
	}
	if FindRule(th, "w_old") != nil || dropped(res, "w_old") != 1 {
		t.Fatalf("the old wake was not dropped: %+v", res.Events)
	}
}

func dropped(res Result, rule string) int {
	n := 0
	for _, ev := range res.Events {
		if d, ok := ev.Data.(map[string]any); ok && ev.Type == EventRuleDropped && d["rule"] == rule {
			n++
		}
	}
	return n
}
