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
	req := ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, Args: map[string]any{"head": landHead},
		Settle: settle, SettleAuto: auto}
	if !settle {
		req.After = "follow up"
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1", Args: req}, now)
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

// heldSettleAsk is #88 with pending CI and a held merge ask; settle and auto
// are the ask's settle and the project's "Agent says done" = Settle.
func heldSettleAsk(t *testing.T, settle, auto bool, now time.Time) *Thread {
	t.Helper()
	th := prThread(t, landURL, now)
	th, _, _, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: landURL, Repo: "acme/app", Number: 88, State: "OPEN", Checks: ChecksPending, Head: landHead, CheckedAt: &now}}, now)
	if err != nil {
		t.Fatal(err)
	}
	req := ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, Args: map[string]any{"head": landHead},
		Settle: settle, SettleAuto: auto}
	if !settle {
		req.After = "follow up"
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1", Args: req}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 0 || len(th.HeldAsks) != 1 {
		t.Fatalf("setup: expected held ask, got decisions=%d held=%d", len(th.Decisions), len(th.HeldAsks))
	}
	return th
}

func settleClearedNotice(th *Thread, cid string) *Notice {
	key := "owner:settle-on-land:" + cid
	for i, n := range th.Feed.Queue {
		if n.Key == key {
			return &th.Feed.Queue[i]
		}
	}
	return nil
}

// V0.merge-settle (4), V0.merge-settle-send, SPEC 7.6: another thread's
// thread_send (from != "") must keep SettleOnLand intact on a held merge ask
// or an in-flight merge, while still clearing t.SettleAsk on a new run.
func TestThreadSendKeepsSettleOnLand(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	t.Run("held_ask", func(t *testing.T) {
		th := heldSettleAsk(t, true, true, now)
		cid := th.Changes[0].ID
		at := now.Add(time.Minute)
		th, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, From: "t_sibling", Kind: "thread.send", Thread: "t1",
			Args: Args{"text": "FYI: sibling update"}}, at)
		if err != nil {
			t.Fatal(err)
		}
		if th.Changes[0].SettleOnLand == nil {
			t.Fatal("thread_send dropped SettleOnLand on a held merge ask")
		}
		if n := settleClearedNotice(th, cid); n != nil {
			t.Fatalf("unexpected cleared notice on thread_send: %+v", n)
		}
		// The sibling FYI turn starts and finishes before CI turns green.
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunStarted, Thread: "t1"}, at.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Thread: "t1", Args: RunEndedArgs{}}, at.Add(10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		// CI goes green and auto-merge runs; merge success stays Next and landing settles.
		greenAt := at.Add(time.Minute)
		th, _, _, err = Reduce(th, &View{}, greenPR(landURL, landHead, greenAt), greenAt)
		if err != nil {
			t.Fatal(err)
		}
		th, _ = landMerge(t, th, true, greenAt.Add(time.Minute))
		if n := mergeResultNotice(th); n == nil || n.Urgency == Wake {
			t.Fatalf("merge success woke agent after sibling thread_send: %+v", th.Feed.Queue)
		}
		landAt := greenAt.Add(2 * time.Minute)
		th, _, _, err = Reduce(th, &View{}, mergedPR(landAt), landAt)
		if err != nil {
			t.Fatal(err)
		}
		if th.Settle.At == nil {
			t.Fatalf("thread did not settle on landing after sibling thread_send")
		}
	})

	t.Run("in_flight_merge", func(t *testing.T) {
		th := settleAsk(t, true, true, now)
		th, ef := startMerge(t, th, now.Add(time.Minute))
		cid := th.Changes[0].ID
		at := now.Add(2 * time.Minute)
		th, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, From: "t_sibling", Kind: "thread.send", Thread: "t1",
			Args: Args{"text": "FYI: sibling update"}}, at)
		if err != nil {
			t.Fatal(err)
		}
		if th.Changes[0].SettleOnLand == nil {
			t.Fatal("thread_send dropped SettleOnLand on an in-flight merge")
		}
		if n := settleClearedNotice(th, cid); n != nil {
			t.Fatalf("unexpected cleared notice on thread_send: %+v", n)
		}
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunStarted, Thread: "t1"}, at.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resAt := at.Add(time.Minute)
		th, _, _, err = Reduce(th, &View{}, Input{Source: FromEffect("fx1"), Kind: KindEffectResult, Thread: "t1",
			Args: EffectResult{Effect: ef, OK: true, Text: "merged"}}, resAt)
		if err != nil {
			t.Fatal(err)
		}
		if n := mergeResultNotice(th); n == nil || n.Urgency == Wake {
			t.Fatalf("merge success woke agent after sibling thread_send: %+v", th.Feed.Queue)
		}
		landAt := resAt.Add(time.Minute)
		th, _, _, err = Reduce(th, &View{}, mergedPR(landAt), landAt)
		if err != nil {
			t.Fatal(err)
		}
		if !SettlesWhenDone(th) {
			t.Fatal("landing did not arm settle-when-done while sibling turn ran")
		}
		// Once the sibling turn ends, the thread settles.
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Thread: "t1", Args: RunEndedArgs{}}, landAt.Add(10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if th.Settle.At == nil {
			t.Fatalf("thread did not settle once sibling turn ended after landing")
		}
	})

	t.Run("settle_ask_still_cleared_on_new_run", func(t *testing.T) {
		th := settleAsk(t, true, false, now)
		th, _ = landMerge(t, th, true, now.Add(time.Minute))
		th, _, _, err := Reduce(th, &View{}, mergedPR(now.Add(2*time.Minute)), now.Add(2*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if th.SettleAsk == nil {
			t.Fatal("setup: expected SettleAsk chip")
		}
		th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, From: "t_sibling", Kind: "thread.send", Thread: "t1",
			Args: Args{"text": "FYI"}}, now.Add(3*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if th.SettleAsk != nil {
			t.Fatalf("expected t.SettleAsk to be cleared on new run: %+v", th.SettleAsk)
		}
	})
}

// V0.merge-settle (4), V0.merge-settle-send, SPEC 7.6: an owner message
// (from == "") drops SettleOnLand and enqueues a Next notice (delivered with
// that turn) when the change's merge ask is still alive or in flight.
func TestOwnerMessageDropsSettleOnLandWithNextNotice(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	check := func(t *testing.T, th *Thread, at time.Time) *Thread {
		t.Helper()
		cid := th.Changes[0].ID
		th, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.send", Thread: "t1",
			Args: Args{"text": "also update the docs"}}, at)
		if err != nil {
			t.Fatal(err)
		}
		if th.Changes[0].SettleOnLand != nil {
			t.Fatal("owner message did not drop SettleOnLand")
		}
		n := settleClearedNotice(th, cid)
		if n == nil {
			t.Fatalf("expected Next notice when owner message dropped SettleOnLand; queue=%+v", th.Feed.Queue)
		}
		if n.Urgency != Next || n.About != "change:"+cid {
			t.Fatalf("unexpected notice metadata: %+v", n)
		}
		if !strings.Contains(n.What, "PR #88") || !strings.Contains(n.What, "settle: true") || !strings.Contains(n.What, "settle_request") {
			t.Fatalf("unexpected notice text: %q", n.What)
		}
		if wakes(res) {
			t.Fatalf("Next notice must not emit EffectFeed: %+v", res.Effects)
		}
		// Delivered with the owner-message turn (AtTurn).
		th, ns := take(t, th, FeedTake{At: AtTurn}, at)
		found := false
		for _, got := range ns {
			if got.Key == "owner:settle-on-land:"+cid {
				found = true
			}
		}
		if !found {
			t.Fatalf("cleared notice not delivered at AtTurn: %+v", ns)
		}
		// Finish the owner-message turn so the thread is idle when the PR lands.
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunStarted, Thread: "t1"}, at.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Thread: "t1", Args: RunEndedArgs{}}, at.Add(10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return th
	}

	t.Run("held_ask", func(t *testing.T) {
		th := heldSettleAsk(t, true, true, now)
		at := now.Add(time.Minute)
		th = check(t, th, at)
		// When the PR later lands, it must not auto-settle.
		greenAt := at.Add(time.Minute)
		th, _, _, err := Reduce(th, &View{}, greenPR(landURL, landHead, greenAt), greenAt)
		if err != nil {
			t.Fatal(err)
		}
		th, _ = landMerge(t, th, true, greenAt.Add(time.Minute))
		landAt := greenAt.Add(2 * time.Minute)
		th, _, _, err = Reduce(th, &View{}, mergedPR(landAt), landAt)
		if err != nil {
			t.Fatal(err)
		}
		if th.Settle.At != nil || th.SettleAsk != nil {
			t.Fatalf("landing settled after owner message cleared SettleOnLand: settle=%+v ask=%+v", th.Settle, th.SettleAsk)
		}
	})

	t.Run("in_flight_merge", func(t *testing.T) {
		th := settleAsk(t, true, true, now)
		th, _ = startMerge(t, th, now.Add(time.Minute))
		at := now.Add(2 * time.Minute)
		th = check(t, th, at)
		landAt := at.Add(time.Minute)
		th, _, _, err := Reduce(th, &View{}, mergedPR(landAt), landAt)
		if err != nil {
			t.Fatal(err)
		}
		if th.Settle.At != nil || th.SettleAsk != nil {
			t.Fatalf("landing settled after owner message cleared SettleOnLand: settle=%+v ask=%+v", th.Settle, th.SettleAsk)
		}
	})
}

// V0.merge-settle-send, SPEC 7.6: an owner message enqueues no cleared notice
// when SettleOnLand was nil or when no merge ask is alive or in flight.
func TestOwnerMessageWithoutAliveMergeAskNoNotice(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	t.Run("no_settle_on_land", func(t *testing.T) {
		th := heldSettleAsk(t, false, true, now)
		cid := th.Changes[0].ID
		th, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.send", Thread: "t1",
			Args: Args{"text": "one more thing"}}, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if n := settleClearedNotice(th, cid); n != nil {
			t.Fatalf("unexpected notice when SettleOnLand was nil: %+v", n)
		}
	})

	t.Run("no_alive_ask_or_inflight_merge", func(t *testing.T) {
		th := prThread(t, landURL, now)
		cid := th.Changes[0].ID
		th.Changes[0].SettleOnLand = &SettleOnLand{At: now, Why: "PR #88 merged", Auto: true}
		th, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.send", Thread: "t1",
			Args: Args{"text": "one more thing"}}, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if th.Changes[0].SettleOnLand != nil {
			t.Fatal("owner message did not drop stale SettleOnLand")
		}
		if n := settleClearedNotice(th, cid); n != nil {
			t.Fatalf("unexpected notice without alive ask or in-flight merge: %+v", n)
		}
	})
}
