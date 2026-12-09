package core

import (
	"strings"
	"testing"
	"time"
)

// V0.merge-settle: a merge ask can carry the agent's "nothing is left after
// this lands". The landing then does what settle_request would, by the
// project's setting the engine read at the ask, and the merge's success does
// not wake the agent. A merge that does not happen drops the word and wakes.

const landHead = "abc1234def5678"
const landURL = "https://github.com/acme/app/pull/88"

// settleAsk is #88 with green CI and the agent's merge ask; settle and auto
// are the ask's settle and the project's "Agent says done" = Settle.
func settleAsk(t *testing.T, settle, auto bool, now time.Time) *Thread {
	t.Helper()
	th := prThread(t, landURL, now)
	th, _, _, err := Reduce(th, &View{}, greenPR(landURL, landHead, now), now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, Args: map[string]any{"head": landHead},
			Settle: settle, SettleAuto: auto}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 1 {
		t.Fatalf("setup: the ask is not open: %+v", th.Decisions)
	}
	return th
}

// autoMerged approves the ask by the repo's setting and runs the merge with
// the result ok.
func landMerge(t *testing.T, th *Thread, ok bool, at time.Time) (*Thread, Result) {
	t.Helper()
	th, _, res, err := Reduce(th, &View{}, autoIn("acme/app"), at)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Effects) == 0 {
		t.Fatalf("no merge effect: %+v", res)
	}
	var ef Effect
	for _, e := range res.Effects {
		if e.Kind == EffectRun {
			ef = e
		}
	}
	text := "merged"
	if !ok {
		text = "GraphQL: Pull request is not mergeable"
	}
	th, _, res, err = Reduce(th, &View{}, Input{Source: FromEffect("fx1"), Kind: KindEffectResult, Thread: "t1",
		Args: EffectResult{Effect: ef, OK: ok, Text: text}}, at)
	if err != nil {
		t.Fatal(err)
	}
	return th, res
}

// mergedPR is the poller reading #88 merged.
func mergedPR(at time.Time) Input {
	return Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: landURL, Repo: "acme/app", Number: 88, State: "MERGED", MergeSHA: "fedcba9876543210", Checks: ChecksPass, MergeState: "CLEAN", Head: landHead, CheckedAt: &at}}
}

// mergeNotice is the queued notice of the merge's result.
func mergeNotice(th *Thread) *Notice {
	for i, n := range th.Feed.Queue {
		if strings.Contains(n.What, "pr.merge") || strings.Contains(n.What, "merge") && strings.Contains(n.What, "PR #88") {
			return &th.Feed.Queue[i]
		}
	}
	return nil
}

func TestMergeAskWithSettleDoesNotWakeOnSuccessAndShowsTheChip(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	th := settleAsk(t, true, false, now)
	th, _ = landMerge(t, th, true, now.Add(time.Minute))
	n := mergeNotice(th)
	if n == nil || !strings.Contains(n.What, "succeeded") {
		t.Fatalf("no merge notice: %+v", th.Feed.Queue)
	}
	if n.Urgency == Wake {
		t.Fatalf("the merge's success wakes an agent that said nothing is left: %+v", n)
	}
	if th.Feed.wakes(now.Add(time.Minute)) {
		t.Fatalf("the feed wakes the agent: %+v", th.Feed.Queue)
	}
	at := now.Add(2 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	if th.SettleAsk == nil || th.SettleAsk.Why != "PR #88 merged" {
		t.Fatalf("Ask me: the landing does not show the Settle chip: %+v", th.SettleAsk)
	}
	if th.Settle.At != nil || SettlesWhenDone(th) {
		t.Fatal("Ask me: Fyr settled without the owner's press")
	}
	if th.Changes[0].SettleOnLand != nil {
		t.Fatal("the intent outlived the landing")
	}
}

func TestMergeAskWithSettleSettlesOnLandWhenTheProjectSettles(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	th := settleAsk(t, true, true, now)
	th, _ = landMerge(t, th, true, now.Add(time.Minute))
	if th.Settle.At != nil {
		t.Fatal("settled before the PR landed")
	}
	at := now.Add(2 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	if th.Settle.At == nil {
		t.Fatalf("Settle: the landed thread with nothing left did not settle; rules %+v", th.Rules)
	}
}

func TestMergeAskWithoutSettleStillWakes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	th := settleAsk(t, false, true, now)
	th, _ = landMerge(t, th, true, now.Add(time.Minute))
	if n := mergeNotice(th); n == nil || n.Urgency != Wake {
		t.Fatalf("the default merge notice must wake: %+v", th.Feed.Queue)
	}
	at := now.Add(2 * time.Minute)
	th, _, _, _ = Reduce(th, &View{}, mergedPR(at), at)
	if th.Settle.At != nil || th.SettleAsk != nil || SettlesWhenDone(th) {
		t.Fatal("a merge settled a thread whose agent did not say so (SPEC 7.6)")
	}
}

func TestMergeAskWithSettleFailedMergeWakesAndDrops(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	th := settleAsk(t, true, true, now)
	th, _ = landMerge(t, th, false, now.Add(time.Minute))
	if th.Changes[0].SettleOnLand != nil {
		t.Fatal("a failed merge kept the intent")
	}
	if !th.Feed.wakes(now.Add(time.Minute)) {
		t.Fatalf("a failed merge does not wake the agent: %+v", th.Feed.Queue)
	}
}

func TestMergeAskWithSettleDeclinedOrRedDrops(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	// declined by the owner
	th := settleAsk(t, true, true, now)
	th, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1",
		Args: Args{"decisionId": "d_merge", "allow": false}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].SettleOnLand != nil {
		t.Fatal("a declined merge kept the intent")
	}
	// CI turns red before the merge
	th = settleAsk(t, true, true, now)
	red := now.Add(time.Minute)
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: landURL, Repo: "acme/app", Number: 88, State: "OPEN", Checks: ChecksFail, Head: "0123456789abcd", CheckedAt: &red}}, red)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].SettleOnLand != nil {
		t.Fatal("a closed ask kept the intent")
	}
	if !th.Feed.wakes(red) {
		t.Fatalf("the closed ask does not wake the agent: %+v", th.Feed.Queue)
	}
}

func TestSettleOnlyWithMerge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	th := prThread(t, landURL, now)
	if _, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_dep", Ask: AskFyrDeploy, FyrRepo: true, Settle: true}}, now); err == nil {
		t.Fatal("settle with a deploy was accepted")
	}
}

// startMerge approves the merge ask via auto-merge and returns the EffectRun
// without landing its result yet.
func startMerge(t *testing.T, th *Thread, at time.Time) (*Thread, Effect) {
	t.Helper()
	th, _, res, err := Reduce(th, &View{}, autoIn("acme/app"), at)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Effects {
		if e.Kind == EffectRun {
			return th, e
		}
	}
	t.Fatalf("no merge effect: %+v", res)
	return th, Effect{}
}

// mergeResultNotice is the queued result notice of the merge effect (not the
// PR's own phase: merged fact notice).
func mergeResultNotice(th *Thread) *Notice {
	for i, n := range th.Feed.Queue {
		if strings.HasPrefix(n.Key, "result:") {
			return &th.Feed.Queue[i]
		}
	}
	return nil
}

// V0.merge-settle-land-race (V0.merge-settle, SPEC 5.12): if GitHub reports
// the PR merged before effect.result lands (consuming c.SettleOnLand first),
// a succeeded merge with settle: true still stays Next and never wakes the
// agent; a merge without settle or a failed merge still wakes.
func TestMergeAskWithSettleObservedMergedBeforeEffectResultDoesNotWake(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	for _, auto := range []bool{false, true} {
		th := settleAsk(t, true, auto, now)
		th, ef := startMerge(t, th, now.Add(time.Minute))
		// Poll observes MERGED before effect.result lands.
		at := now.Add(2 * time.Minute)
		th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
		if err != nil {
			t.Fatal(err)
		}
		if th.Changes[0].SettleOnLand != nil {
			t.Fatalf("auto=%v: settle intent survived landing", auto)
		}
		if auto && th.Settle.At == nil {
			t.Fatalf("auto=true: thread did not settle on landing")
		}
		if !auto && th.SettleAsk == nil {
			t.Fatalf("auto=false: Settle chip not shown on landing")
		}
		// Now effect.result (ok: true) arrives.
		resAt := at.Add(400 * time.Millisecond)
		th, _, _, err = Reduce(th, &View{}, Input{Source: FromEffect("fx1"), Kind: KindEffectResult, Thread: "t1",
			Args: EffectResult{Effect: ef, OK: true, Text: "merged"}}, resAt)
		if err != nil {
			t.Fatal(err)
		}
		n := mergeResultNotice(th)
		if n == nil || !strings.Contains(n.What, "succeeded") {
			t.Fatalf("auto=%v: no merge notice: %+v", auto, th.Feed.Queue)
		}
		if n.Urgency == Wake {
			t.Fatalf("auto=%v: merge success wakes agent after PR already landed: %+v", auto, n)
		}
		if th.Feed.wakes(resAt) {
			t.Fatalf("auto=%v: feed wakes agent: %+v", auto, th.Feed.Queue)
		}
	}

	// Control: a merge without settle still wakes even when PR merged first.
	th := settleAsk(t, false, false, now)
	th, ef := startMerge(t, th, now.Add(time.Minute))
	at := now.Add(2 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	resAt := at.Add(400 * time.Millisecond)
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromEffect("fx2"), Kind: KindEffectResult, Thread: "t1",
		Args: EffectResult{Effect: ef, OK: true, Text: "merged"}}, resAt)
	if err != nil {
		t.Fatal(err)
	}
	if n := mergeResultNotice(th); n == nil || n.Urgency != Wake {
		t.Fatalf("merge without settle must still wake: %+v", th.Feed.Queue)
	}

	// Control: a failed merge with settle still wakes even if PR was observed merged.
	th = settleAsk(t, true, false, now)
	th, ef = startMerge(t, th, now.Add(time.Minute))
	th, _, _, err = Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromEffect("fx3"), Kind: KindEffectResult, Thread: "t1",
		Args: EffectResult{Effect: ef, OK: false, Text: "GraphQL: Pull request is not mergeable"}}, resAt)
	if err != nil {
		t.Fatal(err)
	}
	if !th.Feed.wakes(resAt) {
		t.Fatalf("failed merge must still wake: %+v", th.Feed.Queue)
	}
}
