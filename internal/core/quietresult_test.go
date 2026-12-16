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

// hasEffectKind reports whether res contains an effect of kind k.
func hasEffectKind(res Result, k EffectKind) bool {
	for _, ef := range res.Effects {
		if ef.Kind == k {
			return true
		}
	}
	return false
}

// V0.external-merge-void-wake (amends V0.quiet-void-notyet (1)): when a PR with
// an open or held pr.merge ask merges outside Fyr and neither settle nor then
// was given, the void notice wakes the agent with clear next-step text.
func TestVoidAskOnExternalMergeWakesWithoutSettleOrThen(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	later := now.Add(time.Minute)

	t.Run("open ask", func(t *testing.T) {
		t.Parallel()
		url := "https://github.com/acme/app/pull/88"
		th := askMerge(t, url, now)
		th, _, res, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
			Args: PR{URL: url, Repo: "acme/app", Number: 88, State: PRMerged, Checks: ChecksPass, CheckedAt: &later}}, later)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.Decisions) != 0 {
			t.Fatalf("open ask remained: %+v", th.Decisions)
		}
		d := closedEvent(res, "d_merge")
		if d == nil || d["void"] != true || d["done"] != true || d["landed"] != true {
			t.Fatalf("expected void+done+landed decision.closed, got %+v", d)
		}
		n := queuedWith(th, "is void")
		if n == nil {
			t.Fatalf("the agent is not told: %+v", th.Feed.Queue)
		}
		if n.Urgency != Wake {
			t.Errorf("external merge void without settle/then: urgency %q, want wake", n.Urgency)
		}
		if !strings.Contains(n.What, "settle_request") {
			t.Errorf("external merge void notice should guide post-merge/settle_request: %q", n.What)
		}
		if !th.Feed.wakes(later) || !hasEffectKind(res, EffectFeed) {
			t.Errorf("external merge void did not wake agent: wakes=%v effects=%+v", th.Feed.wakes(later), res.Effects)
		}
	})

	t.Run("held ask", func(t *testing.T) {
		t.Parallel()
		th, _ := heldAsk(t, now)
		if len(th.HeldAsks) != 1 {
			t.Fatalf("setup: expected 1 held ask, got %+v", th.HeldAsks)
		}
		th, _, res, err := Reduce(th, &View{}, askPR(later, func(p *PR) { p.State, p.Checks = PRMerged, ChecksPass }), later)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.HeldAsks) != 0 || len(th.Decisions) != 0 {
			t.Fatalf("held ask remained: held=%+v dec=%+v", th.HeldAsks, th.Decisions)
		}
		d := closedEvent(res, "d_merge")
		if d == nil || d["void"] != true || d["done"] != true || d["landed"] != true {
			t.Fatalf("expected void+done+landed decision.closed, got %+v", d)
		}
		n := queuedWith(th, "is void")
		if n == nil {
			t.Fatalf("the agent is not told: %+v", th.Feed.Queue)
		}
		if n.Urgency != Wake {
			t.Errorf("held external merge void without settle/then: urgency %q, want wake", n.Urgency)
		}
		if !strings.Contains(n.What, "settle_request") {
			t.Errorf("held external merge void notice should guide post-merge/settle_request: %q", n.What)
		}
		if !th.Feed.wakes(later) || !hasEffectKind(res, EffectFeed) {
			t.Errorf("held external merge void did not wake agent: wakes=%v effects=%+v", th.Feed.wakes(later), res.Effects)
		}
	})
}

// V0.external-merge-void-wake (amends V0.quiet-void-notyet (1)): when settle or
// then is set on an open or held pr.merge ask, an external merge keeps the void
// notice Next and lets settleOnLand / armThenOnLand handle the landing.
func TestVoidAskOnExternalMergeStaysNextWithSettleOrThen(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	later := now.Add(time.Minute)

	cases := []struct {
		name   string
		held   bool
		settle bool
		then   *ThenOnLand
	}{
		{"open ask with settle", false, true, nil},
		{"open ask with then", false, false, &ThenOnLand{Stage: "dev", Type: CondDeployTo("dev")}},
		{"held ask with settle", true, true, nil},
		{"held ask with then", true, false, &ThenOnLand{Stage: "dev", Type: CondDeployTo("dev")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			initPR := askPR(now, func(p *PR) {
				if !tc.held {
					p.Checks, p.MergeState, p.Base = ChecksPass, "CLEAN", "main"
				}
			})
			th, _, _, err := Reduce(&Thread{ID: "t1"}, &View{}, initPR, now)
			if err != nil {
				t.Fatal(err)
			}
			th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
				Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, Settle: tc.settle, SettleAuto: tc.settle, Then: tc.then}}, now)
			if err != nil {
				t.Fatal(err)
			}
			if tc.held && len(th.HeldAsks) != 1 || !tc.held && len(th.Decisions) != 1 {
				t.Fatalf("setup: held=%d decisions=%d", len(th.HeldAsks), len(th.Decisions))
			}
			th, _, res, err := Reduce(th, &View{}, askPR(later, func(p *PR) { p.State, p.Checks = PRMerged, ChecksPass }), later)
			if err != nil {
				t.Fatal(err)
			}
			n := queuedWith(th, "is void")
			if n == nil {
				t.Fatalf("the agent is not told: %+v", th.Feed.Queue)
			}
			if n.Urgency != Next {
				t.Errorf("%s: urgency %q, want next", tc.name, n.Urgency)
			}
			if th.Feed.wakes(later) || hasEffectKind(res, EffectFeed) {
				t.Errorf("%s: unexpectedly woke agent: wakes=%v effects=%+v", tc.name, th.Feed.wakes(later), res.Effects)
			}
			if tc.settle && th.Settle.At == nil {
				t.Errorf("%s: SettleOnLand did not settle the thread", tc.name)
			}
			if tc.then != nil && FindRule(th, thenRuleID(th.Changes[0].ID)) == nil {
				t.Errorf("%s: ThenOnLand did not arm stage watch", tc.name)
			}
		})
	}
}

// V0.quiet-void-notyet (1), V0.external-merge-void-wake: voiding a merge ask
// because the change is marked done, abandoned, or reverted stays Next.
func TestVoidAskOnEndedOrDoneChangeIsNext(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	later := now.Add(time.Minute)

	t.Run("marked done open", func(t *testing.T) {
		t.Parallel()
		url := "https://github.com/acme/app/pull/88"
		th := askMerge(t, url, now)
		th, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: KindChangeDone, Thread: "t1",
			Args: Args{"change": th.Changes[0].ID}}, later)
		if err != nil {
			t.Fatal(err)
		}
		n := queuedWith(th, "is void")
		if n == nil || n.Urgency != Next {
			t.Fatalf("marked done open ask: notice %+v, want next", n)
		}
		if th.Feed.wakes(later) || hasEffectKind(res, EffectFeed) {
			t.Fatalf("marked done open ask woke agent: effects=%+v", res.Effects)
		}
	})

	t.Run("marked done held", func(t *testing.T) {
		t.Parallel()
		th, _ := heldAsk(t, now)
		th, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: KindChangeDone, Thread: "t1",
			Args: Args{"change": th.Changes[0].ID}}, later)
		if err != nil {
			t.Fatal(err)
		}
		n := queuedWith(th, "is void")
		if n == nil || n.Urgency != Next {
			t.Fatalf("marked done held ask: notice %+v, want next", n)
		}
		if th.Feed.wakes(later) || hasEffectKind(res, EffectFeed) {
			t.Fatalf("marked done held ask woke agent: effects=%+v", res.Effects)
		}
	})

	t.Run("abandoned open", func(t *testing.T) {
		t.Parallel()
		url := "https://github.com/acme/app/pull/88"
		th := askMerge(t, url, now)
		th, _, res, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
			Args: PR{URL: url, Repo: "acme/app", Number: 88, State: PRClosed, Checks: ChecksPass, CheckedAt: &later}}, later)
		if err != nil {
			t.Fatal(err)
		}
		n := queuedWith(th, "is void")
		if n == nil || n.Urgency != Next {
			t.Fatalf("abandoned open ask: notice %+v, want next", n)
		}
		if th.Feed.wakes(later) || hasEffectKind(res, EffectFeed) {
			t.Fatalf("abandoned open ask woke agent: effects=%+v", res.Effects)
		}
	})

	t.Run("abandoned held", func(t *testing.T) {
		t.Parallel()
		th, _ := heldAsk(t, now)
		th, _, res, err := Reduce(th, &View{}, askPR(later, func(p *PR) { p.State = PRClosed }), later)
		if err != nil {
			t.Fatal(err)
		}
		n := queuedWith(th, "is void")
		if n == nil || n.Urgency != Next {
			t.Fatalf("abandoned held ask: notice %+v, want next", n)
		}
		if th.Feed.wakes(later) || hasEffectKind(res, EffectFeed) {
			t.Fatalf("abandoned held ask woke agent: effects=%+v", res.Effects)
		}
	})

	t.Run("reverted", func(t *testing.T) {
		t.Parallel()
		url := "https://github.com/acme/app/pull/88"
		th := askMerge(t, url, now)
		th.Changes[0].Phase = PhaseReverted
		th.Changes[0].PR.State = PRMerged
		evs := voidAsks(th)
		if len(evs) != 1 {
			t.Fatalf("expected 1 void event, got %+v", evs)
		}
		ns := resultNotices(Reduced{Before: th, After: th, Events: evs})
		if len(ns) != 1 || ns[0].Urgency != Next {
			t.Fatalf("reverted void: notices %+v, want single Next", ns)
		}
	})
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
