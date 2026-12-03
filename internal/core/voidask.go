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
		if why, done := askVoidWhy(t, d); why != "" {
			evs = append(evs, voidClosed(d, why, done))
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

// voidClosed is the decision.closed event of the void ask d. done marks a
// void whose reason is that the change ended (done, landed, abandoned,
// reverted): the agent hears that end in the change's own notice, so this
// one waits for its next step (V0.quiet-void-notyet (1)).
func voidClosed(d Decision, why string, done bool) Event {
	data := map[string]any{
		"id": d.ID, "answer": "void: " + why, "void": true, "reason": why,
		"action": d.Effect.Action, "args": d.Effect.Args,
	}
	if done {
		data["done"] = true
	}
	return Event{"decision.closed", data}
}

// askVoid is why the effect ask d no longer applies, or "".
func askVoid(t *Thread, d Decision) string {
	why, _ := askVoidWhy(t, d)
	return why
}

// askVoidWhy is askVoid, and whether the reason is that the change ended.
func askVoidWhy(t *Thread, d Decision) (string, bool) {
	if d.Kind != DecisionEffect || d.Effect == nil {
		return "", false
	}
	a := d.Effect.Args
	// V0.101: an archived thread's asks are void, and so is an ask on a done
	// change (a deploy ask follows the merge and stays).
	if t.ArchivedAt != nil {
		return "the thread is archived", false
	}
	if id, _ := a["change"].(string); id != "" {
		if c := FindChange(t, id); c != nil && c.Phase.Ended() {
			return fmt.Sprintf("%q is %s", c.Title, c.Phase), true
		} else if c != nil && c.IsDone() && d.Effect.Action != FyrDeploy {
			return fmt.Sprintf("%q is done", c.Title), true
		}
	}
	if fx := FyrEffects[d.Effect.Action]; fx != nil && fx.OnPR {
		url, _ := a["pr"].(string)
		if c := changeByPR(t, url); url != "" && c != nil && !c.Phase.InFlight() {
			return fmt.Sprintf("%q is %s", c.Title, c.Phase), true
		}
	}
	return "", false
}
