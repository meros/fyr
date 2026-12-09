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
	}
	c.UpdatedAt = now
	return Result{}, nil
}

// trainNotices: blocks, a member that broke the train or was left out for a
// conflict (it wakes the agent); else joining a train ("do not push to catch
// up") and passing it. The reason is the line.
func trainNotices(r Reduced, blocks bool) []Notice {
	if r.In.Kind != KindTrainObserved {
		return nil
	}
	var out []Notice
	for i := range r.After.Changes {
		c := &r.After.Changes[i]
		k := condition(c, CondTrain)
		if k == nil || k.Reason == "" || (k.Status == CondFail) != blocks {
			continue
		}
		if was := FindChange(r.Before, c.ID); was != nil {
			if p := condition(was, CondTrain); p != nil && p.Status == k.Status && p.Reason == k.Reason {
				continue
			}
		}
		out = append(out, Notice{About: "change:" + c.ID, Key: "train:" + c.ID, What: "Merge train, " + changeName(c) + ": " + k.Reason})
	}
	return out
}
