package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Decision 0057: an answer that names the head it was given for is refused when
// the merge ask names another now, and the ask stays open.
func TestAMergeAnswerAtAHead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	const head = "aaaa1111bbbb2222"
	answer := func(id string) (*Thread, error) {
		th := &Thread{ID: "t1", Decisions: []Decision{
			{ID: "m1", Kind: DecisionEffect, Effect: &EffectReq{Action: FyrMerge, Args: map[string]any{"head": head}}},
			{ID: "x@y", Kind: DecisionAsk, Async: true, Questions: []Question{{Question: "Q"}}},
		}}
		next, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1",
			Args: Args{"decisionId": id, "allow": false, "answers": map[string]any{"Q": "a"}}}, now)
		if next == nil {
			next = th
		}
		return next, err
	}
	for id, gone := range map[string]string{"m1": "m1", AtHead("m1", head): "m1", AtHead("m1", head[:7]): "m1", "x@y": "x@y"} {
		if th, err := answer(id); err != nil || slices.ContainsFunc(th.Decisions, func(d Decision) bool { return d.ID == gone }) {
			t.Errorf("%s: %v, %d open", id, err, len(th.Decisions))
		}
	}
	for _, id := range []string{AtHead("m1", "cccc3333dddd4444"), AtHead("m1", "")} {
		var rej *Rejection
		if _, err := answer(id); !errors.As(err, &rej) || rej.Code != RejectConflict || rej.Reason != HeadNotSeen {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := answer("gone@" + head); err == nil || !strings.Contains(err.Error(), "no open decision") {
		t.Errorf("no such ask: %v", err)
	}
}
