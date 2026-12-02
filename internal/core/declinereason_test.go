package core

import (
	"strings"
	"testing"
	"time"
)

// declineAsk brings #846's merge ask to the owner (green on its head) and
// answers it with allow false and the given extra args.
func declineAsk(t *testing.T, extra Args) (string, error) {
	t.Helper()
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	th, _ := heldAsk(t, now)
	green := now.Add(5 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, askPR(green, func(p *PR) { p.Checks, p.MergeState, p.Base = ChecksPass, "CLEAN", "main" }), green)
	if err != nil || len(th.Decisions) != 1 {
		t.Fatalf("setup: %v %+v", err, th.Decisions)
	}
	args := Args{"decisionId": "d_merge", "allow": false}
	for k, v := range extra {
		args[k] = v
	}
	th, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1", Args: args}, green)
	if err != nil {
		return "", err
	}
	said := ""
	for _, n := range resultNotices(Reduced{Before: th, After: th, Events: res.Events}) {
		said += n.What
	}
	return said, nil
}

// V0.decline-reason: Not yet tells the agent to wait, not to ask again or ask why.
func TestMergeDeclineNotYet(t *testing.T) {
	said, err := declineAsk(t, Args{"reason": DeclineNotYet})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The owner said not yet for the merge of", "at " + askHead[:7], "do not ask again and do not ask why", "wait for the owner's message, or for a new head that needs a new ask"} {
		if !strings.Contains(said, want) {
			t.Errorf("the agent hears %q; want %q in it", said, want)
		}
	}
	if strings.Contains(said, "The user declined it") {
		t.Errorf("the old empty reason is still there: %q", said)
	}
}

// V0.decline-reason: Change… carries the owner's one line, whole.
func TestMergeDeclineChangeCarriesText(t *testing.T) {
	line := "Split the migration into its own PR first, then rebase this one on it and keep the old column for a week"
	said, err := declineAsk(t, Args{"reason": DeclineChange, "text": "  " + line + "\n"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "The owner wants a change before merging") || !strings.Contains(said, ": "+line) || !strings.Contains(said, "ask again on the new head") {
		t.Errorf("the agent hears %q", said)
	}
}

// V0.decline-reason: Change with no text, or a reason Fyr does not know, is refused.
func TestMergeDeclineBadReason(t *testing.T) {
	for _, extra := range []Args{{"reason": DeclineChange}, {"reason": DeclineChange, "text": "  "}, {"reason": "later"}} {
		if _, err := declineAsk(t, extra); err == nil || !strings.Contains(err.Error(), "bad arguments") {
			t.Errorf("%v: err %v, want bad arguments", extra, err)
		}
	}
}

// V0.decline-reason: a decline without a reason (an older client) still
// tells the agent not to ask why.
func TestMergeDeclinePlainSaysDoNotAskWhy(t *testing.T) {
	said, err := declineAsk(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "was declined by the owner") || !strings.Contains(said, "do not ask why") {
		t.Errorf("the agent hears %q", said)
	}
}
