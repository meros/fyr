package core

import (
	"fmt"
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
	req := ef.Request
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
	if ef.Then != "" && c.landed() && !c.Phase.Ended() {
		return ef.Then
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
			r := Rule{ID: thenRuleID(c.ID), About: c.ID, Purpose: PurposeWatch, CreatedBy: ByAgent, After: AfterDisarm,
				When: Any(
					When{Kind: WhenCondition, Change: c.ID, Type: w.Type, Status: CondOK},
					When{Kind: WhenCondition, Change: c.ID, Type: w.Type, Status: CondFail},
					When{Kind: WhenAt, At: &bound}),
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
