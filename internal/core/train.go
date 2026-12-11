package core

import (
	"errors"
	"time"
)

// V0.merge-train: Fyr tests many PRs of one repo in one merge train (SPEC
// 8.4). Each member's change carries the observed condition CondTrain, so its
// thread reads where it stands as a [Fyr] line, and a member that broke the
// train blocks its thread like a red check.
const (
	CondTrain CondType = "train"
	// KindTrainObserved sets, or with Status "" drops, the train condition
	// of the change that holds a PR, on the head the train tested.
	KindTrainObserved = "train.observed"
)

// TrainObservedArgs is one member's state in a train.
type TrainObservedArgs struct {
	PR     string     `json:"pr"`
	Head   string     `json:"head"`
	Status CondStatus `json:"status,omitempty"`
	Reason string     `json:"reason,omitempty"`
	// Fresh, when set, is the main SHA on which a passed train vouches
	// for Head (V0.fresh-ci); the condition stays as it is.
	Fresh string `json:"fresh,omitempty"`
	// Conflict: the train left the PR out because it conflicts with main
	// or an earlier member (V0.train-notice-wake), not because it broke it.
	Conflict bool `json:"conflict,omitempty"`
}

func init() {
	RegisterKind(&InputKind{Name: KindTrainObserved, From: observed, Reduce: reduceTrainObserved})
}

// reduceTrainObserved applies a train's read to the change that holds the
// PR, only while the change is in flight and the PR is still open on the head
// the train tested (V0.train-late-observed): a push took it out of the train,
// and an old or late train's word on a merged or ended change is not news.
func reduceTrainObserved(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[TrainObservedArgs](in)
	if err != nil {
		return Result{}, err
	}
	if a.PR == "" || a.Head == "" {
		return Result{}, errors.New("train.observed needs the pr and the head")
	}
	c := changeByPR(r.T, a.PR)
	if c == nil || !c.Phase.InFlight() || !c.PR.Open() || !SameHead(c.PR.Head, a.Head) {
		return Result{}, nil
	}
	if a.Fresh != "" {
		c.TrainFresh = &TrainFresh{Head: a.Head, Main: a.Fresh}
	} else if a.Status == "" {
		dropObserved(c, CondTrain)
	} else {
		setCondition(c, CondTrain, a.Status, a.Reason, ByObserved, now)
		// V0.train-notice-wake: each wakes the agent once per head.
		switch {
		case a.Status == CondOK && !mergeAskAlive(r.T, c) && !SameHead(c.TrainTold.Passed, a.Head):
			c.TrainTold.Passed = a.Head
		case a.Status == CondFail && a.Conflict && leftOutNews(r.T, c, a.Head):
			c.TrainTold.LeftOut = a.Head
		}
	}
	c.UpdatedAt = now
	return Result{}, nil
}

// TrainTold is the head on which Fyr last woke the agent about a merge
// train (V0.train-notice-wake): a pass while no merge ask was open, and a
// left-out for a conflict that nothing else told it.
type TrainTold struct {
	Passed  string `json:"passed,omitempty"`
	LeftOut string `json:"leftOut,omitempty"`
}

// leftOutNews reports whether a left-out for a conflict on head tells the
// agent something it does not know: no merge ask is open (its gate closes
// with "it conflicts with main. Next: rebase"), Fyr reads no conflict on the
// PR (the conflict fact wakes it), it was not told on this head, and the
// agent has no newer revision (it rebased already).
func leftOutNews(t *Thread, c *Change, head string) bool {
	if mergeAskAlive(t, c) || SameHead(c.TrainTold.LeftOut, head) {
		return false
	}
	if k := condition(c, CondConflict); k != nil && k.Status == CondFail {
		return false
	}
	if n := len(c.Revisions); n > 0 {
		id := c.Revisions[n-1].ID
		if !SameHead(id, head) && !SameHead(head, id) {
			return false
		}
	}
	return true
}

// trainNotices: blocks, a member that broke the train or was left out for a
// conflict; else joining a train ("do not push to catch up") and passing it.
// The reason is the line. Only what the agent must act on wakes it
// (V0.train-notice-wake): breaking the train; a left-out that nothing else
// told it, once per head; a pass while no merge ask is open, once per head,
// with the next step. The rest waits for its next turn.
func trainNotices(r Reduced, blocks bool) []Notice {
	if r.In.Kind != KindTrainObserved {
		return nil
	}
	a, _ := argsOf[TrainObservedArgs](r.In)
	var out []Notice
	for i := range r.After.Changes {
		c := &r.After.Changes[i]
		k := condition(c, CondTrain)
		if k == nil || k.Reason == "" || (k.Status == CondFail) != blocks {
			continue
		}
		var told TrainTold
		if was := FindChange(r.Before, c.ID); was != nil {
			told = was.TrainTold
			if p := condition(was, CondTrain); p != nil && p.Status == k.Status && p.Reason == k.Reason {
				continue
			}
		}
		n := Notice{About: "change:" + c.ID, Key: "train:" + c.ID, What: "Merge train, " + changeName(c) + ": " + k.Reason}
		switch {
		case k.Status == CondFail && a.Conflict && c.TrainTold.LeftOut == told.LeftOut:
			n.Urgency = Next
		case k.Status == CondOK && c.TrainTold.Passed != told.Passed:
			n.Urgency = Wake
			n.What += ". No merge ask is open: " + askAgain(c)
		}
		out = append(out, n)
	}
	return out
}

// askAgain is a passed member's next step when no merge ask is open.
func askAgain(c *Change) string {
	head := ""
	if c.PR != nil {
		head = " on head " + shortSHA(c.PR.Head)
	}
	if c.PR != nil && c.PR.Checks == ChecksFail {
		return "the runner's failed checks (" + failedNames(c.PR.FailedChecks) + ") still count against a merge, and the train's local/test does not outvote them. Re-run them" + head + " (gh run rerun <run-id> --failed), then ask for the merge again with change_request {ask: \"merge\"}; Fyr holds the ask until CI is green."
	}
	return "ask for the merge again" + head + " with change_request {ask: \"merge\"}."
}
