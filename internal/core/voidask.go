package core

import "fmt"

// voidAsks closes the owner's effect asks whose precondition is gone
// (decision 0024 §5): an ask on a change that is abandoned or reverted, and
// a PR effect (merge, re-run) whose PR is no longer open, for example
// because it merged on GitHub. A deploy ask on a landed change stays: a
// deploy follows the merge. Each void ask is a decision.closed event with
// void: true, which the client shows and the agent feed reports.
func voidAsks(t *Thread) []Event {
	var evs []Event
	keep := t.Decisions[:0:0]
	for _, d := range t.Decisions {
		if d.Kind == DecisionAsk && d.Async && t.ArchivedAt != nil { // V0.ask-tool
			evs = append(evs, Event{"decision.closed", map[string]any{"id": d.ID, "answer": "void: the thread is archived"}})
			continue
		}
		if r := askVoidInfo(t, d); r.why != "" {
			evs = append(evs, voidClosed(d, r))
			continue
		}
		keep = append(keep, d)
	}
	if len(evs) == 0 {
		return nil
	}
	t.Decisions = keep
	if len(t.Decisions) == 0 {
		t.Decisions = nil
	}
	return evs
}

// voidReason describes why an effect ask is void and how the agent feed should
// treat the close (V0.quiet-void-notyet (1), V0.external-merge-void-wake).
type voidReason struct {
	why     string
	done    bool   // the change ended or landed (suppresses "dropped an ask" in the thread log)
	landed  bool   // a pr.merge ask voided because its change landed (c.landed() && !c.Phase.Ended())
	settles bool   // c.SettleOnLand != nil (settleOnLand handles the landing)
	then    string // c.ThenOnLand.Stage when set (armThenOnLand handles the landing)
}

// voidClosed is the decision.closed event of the void ask d. done marks a
// void whose reason is that the change ended or landed; landed marks a
// pr.merge ask voided by an external merge, which wakes the agent unless
// settles or then is set (V0.external-merge-void-wake).
func voidClosed(d Decision, r voidReason) Event {
	data := map[string]any{
		"id": d.ID, "answer": "void: " + r.why, "void": true, "reason": r.why,
		"action": d.Effect.Action, "args": d.Effect.Args,
	}
	if r.done {
		data["done"] = true
	}
	if r.landed {
		data["landed"] = true
	}
	if r.settles {
		data["settles"] = true
	}
	if r.then != "" {
		data["then"] = r.then
	}
	return Event{"decision.closed", data}
}

// askVoid is why the effect ask d no longer applies, or "".
func askVoid(t *Thread, d Decision) string {
	return askVoidInfo(t, d).why
}

// askVoidInfo is askVoid plus whether the change ended or landed with settle/then.
func askVoidInfo(t *Thread, d Decision) voidReason {
	if d.Kind != DecisionEffect || d.Effect == nil {
		return voidReason{}
	}
	a := d.Effect.Args
	// V0.101: an archived thread's asks are void, and so is an ask on a done
	// change (a deploy ask follows the merge and stays).
	if t.ArchivedAt != nil {
		return voidReason{why: "the thread is archived"}
	}
	var c *Change
	if id, _ := a["change"].(string); id != "" {
		c = FindChange(t, id)
	}
	if c == nil {
		if fx := FyrEffects[d.Effect.Action]; fx != nil && fx.OnPR {
			if url, _ := a["pr"].(string); url != "" {
				c = changeByPR(t, url)
			}
		}
	}
	if c == nil {
		return voidReason{}
	}
	if c.Phase.Ended() {
		return voidReason{why: fmt.Sprintf("%q is %s", c.Title, c.Phase), done: true}
	}
	// V0.external-merge-void-wake: checked before c.IsDone() because
	// gateMergeAsks runs after markDone, which already marks a landed PR done.
	if d.Effect.Action == FyrMerge && c.landed() {
		phase := c.Phase
		if phase.InFlight() {
			phase = PhaseLanded
		}
		r := voidReason{
			why:     fmt.Sprintf("%q is %s", c.Title, phase),
			done:    true,
			landed:  true,
			settles: c.SettleOnLand != nil,
		}
		if c.ThenOnLand != nil {
			r.then = c.ThenOnLand.Stage
		}
		return r
	}
	if c.IsDone() && d.Effect.Action != FyrDeploy {
		return voidReason{why: fmt.Sprintf("%q is done", c.Title), done: true}
	}
	if fx := FyrEffects[d.Effect.Action]; fx != nil && fx.OnPR && !c.Phase.InFlight() {
		return voidReason{why: fmt.Sprintf("%q is %s", c.Title, c.Phase), done: true}
	}
	return voidReason{}
}
