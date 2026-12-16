package core

import (
	"strings"
	"testing"
	"time"
)

// V0.quiet-void-notyet: a void ask on a done change and the owner's Not yet
// wait for the agent's next step; the other results still wake it.

// queuedWith is the agent's queued notice whose text has want, or nil.
func queuedWith(th *Thread, want string) *Notice {
	for i := range th.Feed.Queue {
		if strings.Contains(th.Feed.Queue[i].What, want) {
			return &th.Feed.Queue[i]
		}
	}
	return nil
}

// V0.quiet-void-notyet (1): the PR merged elsewhere; its "is void" line says
// the same end as the Next "merged" fact, so it does not wake.
func TestVoidAskOnDoneChangeIsNext(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	url := "https://github.com/acme/app/pull/88"
	th := askMerge(t, url, now)
	later := now.Add(time.Minute)
	th, _, _, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: url, Repo: "acme/app", Number: 88, State: "MERGED", Checks: ChecksPass, CheckedAt: &later}}, later)
	if err != nil {
		t.Fatal(err)
	}
	n := queuedWith(th, "is void")
	if n == nil {
		t.Fatalf("the agent is not told: %+v", th.Feed.Queue)
	}
	if n.Urgency != Next {
		t.Errorf("void on a done change: urgency %q, want next", n.Urgency)
	}
}

// V0.quiet-void-notyet (1), (3): the void notice of an archived thread is
// not about a done change and keeps its wake.
func TestVoidAskForOtherReasonWakes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	th := askMerge(t, "https://github.com/acme/app/pull/88", now)
	at := now.Add(time.Minute)
	th.ArchivedAt = &at
	evs := voidAsks(th)
	if len(evs) != 1 {
		t.Fatalf("no void event: %+v", evs)
	}
	ns := resultNotices(Reduced{Before: th, After: th, Events: evs})
	if len(ns) != 1 || ns[0].Urgency == Next {
		t.Fatalf("void on an archived thread: %+v, want the rule's wake", ns)
	}
}

// declined answers #846's green merge ask with the given decline and
// returns the thread and the result.
func declined(t *testing.T, extra Args) (*Thread, Result, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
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
		t.Fatal(err)
	}
	return th, res, green
}

// V0.quiet-void-notyet (2): Not yet is queued Next, and a new merge ask on
// the same head is refused with the reason, so the agent hears it even if
// it asks before the notice reached it.
func TestNotYetIsNextAndHoldsTheHead(t *testing.T) {
	t.Parallel()
	th, _, at := declined(t, Args{"reason": DeclineNotYet})
	n := queuedWith(th, "said not yet")
	if n == nil {
		t.Fatalf("the agent is not told: %+v", th.Feed.Queue)
	}
	if n.Urgency != Next {
		t.Errorf("Not yet: urgency %q, want next", n.Urgency)
	}
	_, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge2", Change: th.Changes[0].ID, Ask: AskMerge, After: "follow up"}}, at.Add(time.Minute))
	if err == nil || !strings.Contains(err.Error(), "not yet") || !strings.Contains(err.Error(), askHead[:7]) {
		t.Fatalf("a new ask on the declined head: err %v, want a refusal naming not yet and the head", err)
	}
	// A new head is a new ask.
	next := "9999999aa0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5"
	later := at.Add(2 * time.Minute)
	th, _, _, err = Reduce(th, &View{}, askPR(later, func(p *PR) { p.Head, p.Checks, p.MergeState, p.Base = next, ChecksPass, "CLEAN", "main" }), later)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge3", Change: th.Changes[0].ID, Ask: AskMerge, After: "follow up"}}, later); err != nil {
		t.Fatalf("an ask on a new head: %v", err)
	}
}

// V0.quiet-void-notyet (3): Change… and a plain decline still wake.
func TestChangeDeclineStillWakes(t *testing.T) {
	t.Parallel()
	for _, extra := range []Args{{"reason": DeclineChange, "text": "split it"}, nil} {
		th, _, _ := declined(t, extra)
		var n *Notice
		for i := range th.Feed.Queue {
			if strings.Contains(th.Feed.Queue[i].What, "owner") {
				n = &th.Feed.Queue[i]
			}
		}
		if n == nil || n.Urgency != Wake {
			t.Errorf("%v: notice %+v, want a wake", extra, n)
		}
	}
}

// V0.quiet-void-notyet (2): the owner's message lifts Not yet; another
// thread's message does not.
func TestNotYetLiftsOnTheOwnersMessage(t *testing.T) {
	t.Parallel()
	th, _, at := declined(t, Args{"reason": DeclineNotYet})
	ask := func(th *Thread, id string) error {
		_, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
			Args: ChangeRequest{ID: id, Change: th.Changes[0].ID, Ask: AskMerge, After: "follow up"}}, at.Add(2*time.Minute))
		return err
	}
	th2, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: "thread.send", Thread: "t1",
		From: "t_other", Args: Args{"text": "status?"}}, at.Add(time.Minute))
	if err == nil {
		if err := ask(th2, "d_m2"); err == nil {
			t.Errorf("another thread's message lifted Not yet")
		}
	}
	th3, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.send", Thread: "t1",
		Args: Args{"text": "go ahead and ask again"}}, at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := ask(th3, "d_m3"); err != nil {
		t.Errorf("after the owner's message: %v", err)
	}
}
