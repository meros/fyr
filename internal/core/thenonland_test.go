package core

import (
	"strings"
	"testing"
	"time"
)

// V0.merge-then-stage: a merge ask can name the stage the agent waits for.
// The merge's success then does not wake it; the landing arms one watch that
// wakes it when the stage holds the change, fails, or after the hour.

// thenAsk is #88 with green CI and the agent's merge ask waiting for stage
// dev.
func thenAsk(t *testing.T, now time.Time) *Thread {
	t.Helper()
	th := prThread(t, landURL, now)
	th, _, _, err := Reduce(th, &View{}, greenPR(landURL, landHead, now), now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, Args: map[string]any{"head": landHead},
			Then: &ThenOnLand{Stage: "dev", Type: CondDeployTo("dev")}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 1 || th.Changes[0].ThenOnLand == nil {
		t.Fatalf("setup: the ask is not open or has no word: %+v %+v", th.Decisions, th.Changes[0].ThenOnLand)
	}
	return th
}

// thenLanded is thenAsk merged by the repo's setting and read merged.
func thenLanded(t *testing.T, now time.Time) (*Thread, time.Time) {
	t.Helper()
	th := thenAsk(t, now)
	th, _ = landMerge(t, th, true, now.Add(time.Minute))
	at := now.Add(2 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	return th, at
}

func TestMergeAskWithThenDoesNotWakeOnSuccess(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th := thenAsk(t, now)
	th, _ = landMerge(t, th, true, now.Add(time.Minute))
	n := mergeResultNotice(th)
	if n == nil || !strings.Contains(n.What, "succeeded") || !strings.Contains(n.What, "dev") {
		t.Fatalf("no merge notice naming the stage: %+v", th.Feed.Queue)
	}
	if n.Urgency == Wake || th.Feed.wakes(now.Add(time.Minute)) {
		t.Fatalf("the merge's success wakes an agent that waits for a stage: %+v", th.Feed.Queue)
	}
}

func TestMergeAskWithThenArmsOneWatchAtTheLanding(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th, at := thenLanded(t, now)
	c := &th.Changes[0]
	if c.ThenOnLand != nil {
		t.Fatal("the word outlived the landing")
	}
	r := FindRule(th, thenRuleID(c.ID))
	if r == nil || r.Purpose != PurposeWatch || r.CreatedBy != ByAgent || r.Status != RuleArmed {
		t.Fatalf("no watch of the agent's at the landing: %+v", th.Rules)
	}
	if next := r.When.nextCheck(th); next == nil || !next.Equal(at.Add(ThenBound)) {
		t.Fatalf("the watch's bound: %v", next)
	}
	if th.Settle.At != nil || th.SettleAsk != nil {
		t.Fatal("then settled the thread")
	}
}

func TestMergeThenWakesWhenTheStageHolds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for _, state := range []string{"success", "failure"} {
		th, at := thenLanded(t, now)
		th.Feed.Queue = nil
		dep := at.Add(20 * time.Minute)
		th, _, _, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindDeployObserved, Thread: "t1",
			Args: DeployObservedArgs{Change: th.Changes[0].ID, Obs: DeployObs{Deployments: []Deployment{{Env: "dev", State: state}}}}}, dep)
		if err != nil {
			t.Fatal(err)
		}
		// The rules run in the next reduce after the fact.
		th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsClock), Kind: KindClock}, dep)
		if err != nil {
			t.Fatal(err)
		}
		if FindRule(th, thenRuleID(th.Changes[0].ID)) != nil {
			t.Fatalf("%s: the watch did not fire: %+v", state, th.Rules)
		}
		if !th.Feed.wakes(dep) {
			t.Fatalf("%s: the stage does not wake the agent: %+v", state, th.Feed.Queue)
		}
	}
}

func TestMergeThenWakesAtTheBound(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th, at := thenLanded(t, now)
	th.Feed.Queue = nil
	early := at.Add(ThenBound - time.Minute)
	th, _, _, err := Reduce(th, &View{}, Input{Source: Observer(ObsClock), Kind: KindClock}, early)
	if err != nil {
		t.Fatal(err)
	}
	if th.Feed.wakes(early) {
		t.Fatalf("woken before the bound: %+v", th.Feed.Queue)
	}
	late := at.Add(ThenBound)
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsClock), Kind: KindClock}, late)
	if err != nil {
		t.Fatal(err)
	}
	if !th.Feed.wakes(late) {
		t.Fatalf("the bound does not wake the agent: %+v %+v", th.Feed.Queue, th.Rules)
	}
}

func TestMergeThenFailedMergeWakesAndDrops(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th := thenAsk(t, now)
	th, _ = landMerge(t, th, false, now.Add(time.Minute))
	if th.Changes[0].ThenOnLand != nil {
		t.Fatal("a failed merge kept the word")
	}
	if !th.Feed.wakes(now.Add(time.Minute)) {
		t.Fatalf("a failed merge does not wake the agent: %+v", th.Feed.Queue)
	}
}

func TestMergeThenDeclinedDrops(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th := thenAsk(t, now)
	th, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1",
		Args: Args{"decisionId": "d_merge", "allow": false}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].ThenOnLand != nil {
		t.Fatal("a declined merge kept the word")
	}
}

func TestThenOnlyWithMergeAndNotWithSettle(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th := prThread(t, landURL, now)
	then := &ThenOnLand{Stage: "dev", Type: CondDeployTo("dev")}
	if _, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_dep", Ask: AskFyrDeploy, FyrRepo: true, Then: then}}, now); err == nil {
		t.Fatal("then with a deploy was accepted")
	}
	if _, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_m", Change: th.Changes[0].ID, Ask: AskMerge, Settle: true, Then: then}}, now); err == nil {
		t.Fatal("then with settle was accepted")
	}
}

// V0.merge-settle-land-race (V0.merge-then-stage, SPEC 5.12): if GitHub
// reports the PR merged before effect.result lands (consuming c.ThenOnLand and
// arming the stage watch first), the succeeded merge result still carries the
// stage note, stays Next, and never wakes the agent.
func TestMergeAskWithThenObservedMergedBeforeEffectResultDoesNotWake(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th := thenAsk(t, now)
	th, ef := startMerge(t, th, now.Add(time.Minute))
	at := now.Add(2 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].ThenOnLand != nil {
		t.Fatal("the word survived the landing")
	}
	if r := FindRule(th, thenRuleID(th.Changes[0].ID)); r == nil {
		t.Fatalf("the stage watch was not armed at landing: %+v", th.Rules)
	}
	resAt := at.Add(400 * time.Millisecond)
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromEffect("fx1"), Kind: KindEffectResult, Thread: "t1",
		Args: EffectResult{Effect: ef, OK: true, Text: "merged"}}, resAt)
	if err != nil {
		t.Fatal(err)
	}
	n := mergeResultNotice(th)
	if n == nil || !strings.Contains(n.What, "succeeded") || !strings.Contains(n.What, "dev") {
		t.Fatalf("no merge notice naming the stage: %+v", th.Feed.Queue)
	}
	if n.Urgency == Wake || th.Feed.wakes(resAt) {
		t.Fatalf("merge success wakes agent after PR already landed: %+v", th.Feed.Queue)
	}
}

// V0.then-stage-live: a change that goes live without ever reporting its
// then stage wakes the agent then, not at the hour, and the note says the
// stage was not seen.
func TestMergeThenWakesWhenLiveWithoutTheStage(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th, at := thenLanded(t, now)
	th.Feed.Queue = nil
	dep := at.Add(8 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindDeployObserved, Thread: "t1",
		Args: DeployObservedArgs{Change: th.Changes[0].ID, Obs: DeployObs{Deployments: []Deployment{
			{Env: "development", State: "success"}, {Env: "production", Production: true, State: "success"}}}}}, dep)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsClock), Kind: KindClock}, dep)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].Phase != PhaseLive {
		t.Fatalf("setup: the change is not live: %s", th.Changes[0].Phase)
	}
	if FindRule(th, thenRuleID(th.Changes[0].ID)) != nil {
		t.Fatalf("live did not fire the then watch: %+v", th.Rules)
	}
	if !th.Feed.wakes(dep) {
		t.Fatalf("live does not wake the agent: %+v", th.Feed.Queue)
	}
	var what string
	for _, n := range th.Feed.Queue {
		if strings.HasPrefix(n.About, "rule:then_") {
			what = n.What
		}
	}
	if !strings.Contains(what, "went live") || !strings.Contains(what, "never reported dev") {
		t.Fatalf("the note does not say dev was not seen: %q", what)
	}
}

// V0.then-stage-live: the stage's own ok keeps the ordinary note.
func TestMergeThenStageSeenKeepsItsNote(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	th, at := thenLanded(t, now)
	th.Feed.Queue = nil
	dep := at.Add(8 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindDeployObserved, Thread: "t1",
		Args: DeployObservedArgs{Change: th.Changes[0].ID, Obs: DeployObs{Deployments: []Deployment{
			{Env: "dev", State: "success"}, {Env: "production", Production: true, State: "success"}}}}}, dep)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range th.Feed.Queue {
		if strings.HasPrefix(n.About, "rule:then_") && strings.Contains(n.What, "never reported") {
			t.Fatalf("a seen stage is called unseen: %q", n.What)
		}
	}
}
