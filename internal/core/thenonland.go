package core

import (
	"fmt"
	"strings"
	"time"
)

// V0.merge-then-stage: an agent whose next step after a merge is a check on
// a playbook stage says so with the merge ask (change_request {change, ask:
// "merge", then: "<stage>"}). The merge's success then waits for its next
// turn instead of waking it, and the landing arms one watch of the agent's
// that wakes it when the stage holds the change, fails there, or after
// ThenBound. The word drops exactly when V0.merge-settle's does.

// ThenOnLand is a change's wait intent: the stage, the condition that tells
// it (deploy:<stage>, or deploy for a live stage), and when the agent gave it.
type ThenOnLand struct {
	At    time.Time `json:"at"`
	Stage string    `json:"stage"`
	Type  CondType  `json:"type"`
}

// ThenBound is how long after the landing the watch waits for the stage
// before it wakes the agent anyway. The playbook keeps no stage's usual
// time, so it is the hour.
const ThenBound = time.Hour

// thenRuleID is the watch the landing of change id arms.
func thenRuleID(id string) string { return "then_" + id }

// thenWakeText is what the merge's success notice adds.
func thenWakeText(stage string) string {
	return fmt.Sprintf("Fyr wakes you when it reaches %s, fails there, or after %s.", stage, durText(ThenBound))
}

func durText(d time.Duration) string {
	if d == time.Hour {
		return "1 h"
	}
	return d.String()
}

// thenOnLand is the stage the merge effect's change waits for (still pending,
// or already consumed by the landing before the effect's result arrived,
// V0.merge-settle-land-race), or "".
func thenOnLand(t *Thread, ef Effect) string {
	req := ef.AsRun().Request
	if req == nil || req.Action != FyrMerge {
		return ""
	}
	url, _ := req.Args["pr"].(string)
	c := changeByPR(t, url)
	if c == nil {
		return ""
	}
	if c.ThenOnLand != nil {
		return c.ThenOnLand.Stage
	}
	if ef.AsMerge().Then != "" && c.landed() && !c.Phase.Ended() {
		return ef.AsMerge().Then
	}
	return ""
}

// armThenOnLand arms the watch of a landed change with the word, or drops a
// word whose merge will not happen (as settleOnLand does).
func armThenOnLand(t *Thread, now time.Time) []Event {
	var out []Event
	for i := range t.Changes {
		c := &t.Changes[i]
		w := c.ThenOnLand
		switch {
		case w == nil:
			continue
		case c.landed() && !c.Phase.Ended():
			c.ThenOnLand = nil
			if t.ArchivedAt != nil || t.Settle.At != nil {
				continue
			}
			bound := now.Add(ThenBound)
			name := changeName(c)
			whens := []When{
				When{Kind: WhenCondition, Change: c.ID, Type: w.Type, Status: CondOK},
				When{Kind: WhenCondition, Change: c.ID, Type: w.Type, Status: CondFail},
				When{Kind: WhenAt, At: &bound}}
			if w.Type != CondDeploy {
				// V0.then-stage-live: live has passed every stage, so a
				// repo that never reports this one does not hold the
				// agent for the hour.
				whens = append(whens, When{Kind: WhenReached, Change: c.ID, Phase: PhaseLive})
			}
			r := Rule{ID: thenRuleID(c.ID), About: c.ID, Purpose: PurposeWatch, CreatedBy: ByAgent, After: AfterDisarm,
				When: Any(whens...),
				Then: Then{Kind: KindRuleNotify, Args: map[string]any{"note": fmt.Sprintf(
					"%s reached %s, failed there, or did not within %s of its merge; read its %s condition with change_list and do your check on %s",
					name, w.Stage, durText(ThenBound), w.Type, w.Stage)}}}
			ArmRule(t, r, now)
			out = append(out, Event{"then.onLand", map[string]any{"change": c.ID, "stage": w.Stage, "rule": r.ID}})
		case c.Phase.Ended() || c.Dismissed || (!c.InMerge() && !mergeAskAlive(t, c)):
			c.ThenOnLand = nil
		}
	}
	return out
}

// thenLiveUnseen rewrites the note of a then watch whose change went live
// while its stage was never reported (V0.then-stage-live), before the rules
// fire on it in the same reduce: the agent learns Fyr did not see the stage.
func thenLiveUnseen(t *Thread) {
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.Phase != PhaseLive {
			continue
		}
		r := FindRule(t, thenRuleID(c.ID))
		if r == nil || r.Status != RuleArmed || r.Then.Kind != KindRuleNotify {
			continue
		}
		typ, stage := thenWatchStage(r)
		if typ == "" || typ == CondDeploy {
			continue
		}
		if k := condition(c, typ); k != nil && (k.Status == CondOK || k.Status == CondFail) {
			continue
		}
		note := fmt.Sprintf("%s went live, and its repo never reported %s, so Fyr did not see that stage; read its conditions with change_list and do your check on live, or on %s if you can reach it", changeName(c), stage, stage)
		args := map[string]any{}
		for k, v := range r.Then.Args {
			args[k] = v
		}
		args["note"] = note
		r.Then.Args = args
	}
}

// thenWatchStage is the stage condition a then watch waits for, and the
// stage's name.
func thenWatchStage(r *Rule) (CondType, string) {
	for _, w := range r.When.Any {
		if w.Kind == WhenCondition && w.Status == CondOK {
			return w.Type, strings.TrimPrefix(string(w.Type), condDeployPrefix)
		}
	}
	return "", ""
}
