package core

import (
	"strings"
	"testing"
	"time"
)

// SPEC 8.4, V0.train-late-observed: late train.observed ignores changes that
// are not in flight or whose PR is not open.
func TestTrainObservedIgnoresNotInFlightOrClosedPR(t *testing.T) {
	t.Parallel()
	const (
		prURL = "https://github.com/acme/app/pull/42"
		head  = "aaa1111bbbb2222"
		main  = "mmm9999nnnn8888"
	)
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Minute)
	t2 := t0.Add(10 * time.Minute)

	makeThread := func(phase Phase, prState PRState) *Thread {
		th := &Thread{ID: "t_tr", Title: "Train", Cwd: "/w/app", CreatedAt: t0, UpdatedAt: t0}
		c := Change{
			ID:        "c_1",
			Key:       "pr:acme/app#42",
			Kind:      KindCode,
			Title:     "Fix",
			Phase:     phase,
			PhaseBy:   ByObserved,
			CreatedAt: t0,
			UpdatedAt: t1,
			PR:        &PR{URL: prURL, Repo: "acme/app", Number: 42, State: prState, Head: head, Checks: ChecksPass},
		}
		if phase.Reached(PhaseLanded) {
			landed := t1
			c.LandedAt = &landed
			c.Conditions = []Condition{{Type: CondDeploy, Status: CondOK, Source: ByObserved, At: t1}}
		}
		th.Changes = []Change{c}
		return th
	}

	ignoredCases := []struct {
		name    string
		phase   Phase
		prState PRState
	}{
		{"landed+merged", PhaseLanded, PRMerged},
		{"live+merged", PhaseLive, PRMerged},
		{"abandoned+closed", PhaseAbandoned, PRClosed},
		{"abandoned+open", PhaseAbandoned, PROpen},
		{"reverted+open", PhaseReverted, PROpen},
		{"review+merged", PhaseReview, PRMerged},
		{"review+closed", PhaseReview, PRClosed},
		{"review+missing", PhaseReview, PRMissing},
	}

	for _, tc := range ignoredCases {
		t.Run(tc.name, func(t *testing.T) {
			th := makeThread(tc.phase, tc.prState)
			th, res := fstep(t, th, Input{
				Source: Observer(ObsHost),
				Kind:   KindTrainObserved,
				Args:   TrainObservedArgs{PR: prURL, Head: head, Status: CondFail, Reason: "breaks merge train train-42"},
			}, t2)
			c := &th.Changes[0]
			if k := condition(c, CondTrain); k != nil {
				t.Fatalf("late train.observed attached condition %+v", k)
			}
			if b := c.Blocking(); b != "" {
				t.Fatalf("change blocks with %q after ignored train.observed", b)
			}
			if len(th.Feed.Queue) != 0 || wakes(res) {
				t.Fatalf("unexpected feed notice %+v wakes=%v", th.Feed.Queue, wakes(res))
			}
			if !c.UpdatedAt.Equal(t1) {
				t.Fatalf("UpdatedAt moved to %v, want %v", c.UpdatedAt, t1)
			}

			// Fresh vouch is also ignored when not in flight or PR not open.
			th, _ = fstep(t, th, Input{
				Source: Observer(ObsHost),
				Kind:   KindTrainObserved,
				Args:   TrainObservedArgs{PR: prURL, Head: head, Fresh: main},
			}, t2)
			if th.Changes[0].TrainFresh != nil {
				t.Fatalf("late train.observed set TrainFresh: %+v", th.Changes[0].TrainFresh)
			}
		})
	}

	t.Run("in-flight+open still applies", func(t *testing.T) {
		th := makeThread(PhaseReview, PROpen)
		th, _ = fstep(t, th, Input{
			Source: Observer(ObsHost),
			Kind:   KindTrainObserved,
			Args:   TrainObservedArgs{PR: prURL, Head: head, Status: CondFail, Reason: "breaks merge train train-42"},
		}, t2)
		c := &th.Changes[0]
		if k := condition(c, CondTrain); k == nil || k.Status != CondFail || k.Source != ByObserved {
			t.Fatalf("in-flight open PR did not get CondTrain: %+v", k)
		}
		th, _ = fstep(t, th, Input{
			Source: Observer(ObsHost),
			Kind:   KindTrainObserved,
			Args:   TrainObservedArgs{PR: prURL, Head: head, Fresh: main},
		}, t2)
		if th.Changes[0].TrainFresh == nil || th.Changes[0].TrainFresh.Main != main {
			t.Fatalf("in-flight open PR did not get TrainFresh: %+v", th.Changes[0].TrainFresh)
		}
	})
}

// SPEC 8.4, V0.train-late-observed: any transition out of InFlight drops
// observed CondTrain, while preserving agent/owner-set conditions and deploy
// conditions.
func TestLeavingInFlightDropsObservedTrain(t *testing.T) {
	t.Parallel()
	const (
		prURL = "https://github.com/acme/app/pull/55"
		head  = "ccc3333dddd4444"
	)
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(2 * time.Minute)

	openWithTrain := func(trainSource string) *Thread {
		th := &Thread{ID: "t_tr", Title: "Train", Cwd: "/w/app", CreatedAt: t0, UpdatedAt: t0}
		th.Changes = []Change{{
			ID:        "c_1",
			Key:       "app:fix",
			Kind:      KindCode,
			Title:     "Fix",
			Branch:    "fix",
			Targets:   []string{"repo:github.com/acme/app"},
			Phase:     PhaseReview,
			PhaseBy:   ByObserved,
			CreatedAt: t0,
			UpdatedAt: t0,
			PR:        &PR{URL: prURL, Repo: "acme/app", Number: 55, State: PROpen, Head: head, Checks: ChecksPending},
			Conditions: []Condition{
				{Type: CondTrain, Status: CondFail, Reason: "breaks merge train", Source: trainSource, At: t0},
				{Type: CondDeployTo("staging"), Status: CondOK, Source: ByObserved, At: t0},
			},
		}}
		return th
	}

	t.Run("agent abandons open PR", func(t *testing.T) {
		th := openWithTrain(ByObserved)
		if _, err := ReportChange(th, &th.Changes[0], ChangeUpdate{Phase: PhaseAbandoned}, ByAgent, t1); err != nil {
			t.Fatal(err)
		}
		if k := condition(&th.Changes[0], CondTrain); k != nil {
			t.Fatalf("observed CondTrain remained after agent abandon: %+v", k)
		}
		if k := condition(&th.Changes[0], CondDeployTo("staging")); k == nil {
			t.Fatal("deploy condition was dropped")
		}
	})

	t.Run("owner ends change", func(t *testing.T) {
		for _, phase := range []Phase{PhaseAbandoned, PhaseReverted} {
			th := openWithTrain(ByObserved)
			v := &View{User: "owner", Entity: th.ID}
			if _, err := endChange(th, v, Args{"change": "c_1", "phase": string(phase)}, t1); err != nil {
				t.Fatal(err)
			}
			if k := condition(&th.Changes[0], CondTrain); k != nil {
				t.Fatalf("observed CondTrain remained after owner %s: %+v", phase, k)
			}
			if k := condition(&th.Changes[0], CondDeployTo("staging")); k == nil {
				t.Fatalf("deploy condition dropped after owner %s", phase)
			}
		}
	})

	t.Run("UpdateChange leaves InFlight", func(t *testing.T) {
		for _, phase := range []Phase{PhaseLanded, PhaseLive, PhaseAbandoned, PhaseReverted} {
			th := openWithTrain(ByObserved)
			th.Changes[0].PhaseBy = ByAgent
			if err := UpdateChange(th, &th.Changes[0], ChangeUpdate{Phase: phase}, ByAgent, t1); err != nil {
				t.Fatal(err)
			}
			if k := condition(&th.Changes[0], CondTrain); k != nil {
				t.Fatalf("observed CondTrain remained after UpdateChange(%s): %+v", phase, k)
			}
			if k := condition(&th.Changes[0], CondDeployTo("staging")); k == nil {
				t.Fatalf("deploy condition dropped after UpdateChange(%s)", phase)
			}
		}
	})

	t.Run("PRMissing drops observed train", func(t *testing.T) {
		th := openWithTrain(ByObserved)
		ChangePRObserved(th, PR{URL: prURL, Repo: "acme/app", Number: 55, State: PRMissing, Head: head}, t1)
		if k := condition(&th.Changes[0], CondTrain); k != nil {
			t.Fatalf("observed CondTrain remained after PRMissing: %+v", k)
		}
		if k := condition(&th.Changes[0], CondDeployTo("staging")); k == nil {
			t.Fatal("deploy condition dropped after PRMissing")
		}
	})

	t.Run("ChangesSelfDeployed moves to live and drops observed train", func(t *testing.T) {
		th := openWithTrain(ByObserved)
		landed := t0
		th.Changes[0].Phase = PhaseLanded
		th.Changes[0].LandedAt = &landed
		th.Changes[0].PR.State = PRMerged
		th.Changes[0].PR.MergeSHA = "deadbeef1234"
		ChangesSelfDeployed(th, SelfDeployedArgs{Changes: []string{"c_1"}, Build: "build-deadbeef1234"}, t1)
		if th.Changes[0].Phase != PhaseLive {
			t.Fatalf("phase = %s, want live", th.Changes[0].Phase)
		}
		if k := condition(&th.Changes[0], CondTrain); k != nil {
			t.Fatalf("observed CondTrain remained after ChangesSelfDeployed: %+v", k)
		}
		if k := condition(&th.Changes[0], CondDeploy); k == nil || k.Status != CondOK {
			t.Fatalf("deploy condition missing: %+v", k)
		}
	})

	t.Run("host record GitEnded drops observed train", func(t *testing.T) {
		rec := &Change{
			ID:        "r_1",
			Key:       "git:github.com/acme/app#fix",
			Kind:      KindCode,
			Title:     "fix",
			Branch:    "fix",
			Phase:     PhaseWorking,
			PhaseBy:   ByObserved,
			CreatedAt: t0,
			UpdatedAt: t0,
			Conditions: []Condition{
				{Type: CondTrain, Status: CondFail, Reason: "breaks merge train", Source: ByObserved, At: t0},
				{Type: CondDeploy, Status: CondOK, Source: ByObserved, At: t0},
			},
		}
		_, after, _, err := ReduceRecord([]*Change{rec}, Input{
			Source: Observer(ObsGit),
			Kind:   KindGitEnded,
			Args:   GitEnd{Change: "r_1", Merged: true},
		}, t1)
		if err != nil {
			t.Fatal(err)
		}
		if k := condition(after, CondTrain); k != nil {
			t.Fatalf("observed CondTrain remained on host record after GitEnded: %+v", k)
		}
		if k := condition(after, CondDeploy); k == nil {
			t.Fatal("deploy condition dropped on host record")
		}
	})

	t.Run("FoldSamePR drops observed train on landed change", func(t *testing.T) {
		th := openWithTrain(ByObserved)
		landed := t1
		th.Changes = append(th.Changes, Change{
			ID:        "c_2",
			Key:       PRKey("acme/app", 55),
			Kind:      KindCode,
			Title:     "Fix",
			Phase:     PhaseLanded,
			PhaseBy:   ByObserved,
			LandedAt:  &landed,
			CreatedAt: t0,
			UpdatedAt: t1,
			PR:        &PR{URL: prURL, Repo: "acme/app", Number: 55, State: PRMerged, Head: head, CheckedAt: &t1},
		})
		if !FoldSamePR(th, t1) {
			t.Fatal("expected FoldSamePR to fold duplicate PR changes")
		}
		if th.Changes[0].Phase != PhaseLanded {
			t.Fatalf("phase = %s, want landed", th.Changes[0].Phase)
		}
		if k := condition(&th.Changes[0], CondTrain); k != nil {
			t.Fatalf("observed CondTrain remained after FoldSamePR: %+v", k)
		}
		if k := condition(&th.Changes[0], CondDeployTo("staging")); k == nil {
			t.Fatal("deploy condition dropped after FoldSamePR")
		}
	})

	t.Run("agent-set and owner-set CondTrain stay", func(t *testing.T) {
		for _, src := range []string{ByAgent, ByOwner} {
			th := openWithTrain(src)
			ChangePRObserved(th, PR{URL: prURL, Repo: "acme/app", Number: 55, State: PRMerged, Head: head, Checks: ChecksPass}, t1)
			if k := condition(&th.Changes[0], CondTrain); k == nil || k.Source != src {
				t.Fatalf("%s-set CondTrain was dropped on merge: %+v", src, k)
			}
		}
	})
}

// V0.train-notice-wake (#995): a member that passes a train with no merge
// ask open is woken once to ask again on that head; one with an ask open is
// not. A member left out for a conflict wakes its agent at most once per
// head, and not when an open merge ask or a conflict fact tells it already.
func TestTrainNoticeWakesOnlyWithSomethingToDo(t *testing.T) {
	t.Parallel()
	const head = "aaa1111bbbb2222"
	pass := func(train string) TrainObservedArgs {
		return TrainObservedArgs{PR: fprURL, Head: head, Status: CondOK, Reason: "passed in merge train " + train}
	}
	left := func(train string) TrainObservedArgs {
		return TrainObservedArgs{PR: fprURL, Head: head, Status: CondFail, Conflict: true,
			Reason: "conflicts with main or with an earlier PR of merge train " + train + ", so the train left it out"}
	}
	train := func(t *testing.T, th *Thread, a TrainObservedArgs) (*Thread, Result) {
		t.Helper()
		th.Feed.Queue = nil
		return fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindTrainObserved, Args: a}, ct0)
	}
	open := func(t *testing.T, checks Checks) *Thread {
		t.Helper()
		th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: checks, Head: head, FailedChecks: failed(checks)}, ct0)
		return th
	}
	withAsk := func(th *Thread) *Thread {
		th.HeldAsks = []Decision{{ID: "d_1", Kind: DecisionEffect, Effect: &EffectReq{Action: FyrMerge,
			Args: map[string]any{"change": th.Changes[0].ID, "pr": fprURL, "head": head}}}}
		return th
	}

	t.Run("pass without an ask wakes once", func(t *testing.T) {
		th := open(t, ChecksFail)
		th, res := train(t, th, pass("train-1"))
		n := queued(t, th, "train:"+th.Changes[0].ID)
		if n.Urgency != Wake || !wakes(res) || !strings.Contains(n.What, "ask for the merge again") || !strings.Contains(n.What, "gh run rerun") {
			t.Fatalf("pass without an ask: %+v wakes=%v", n, wakes(res))
		}
		th, res = train(t, th, pass("train-2"))
		if wakes(res) {
			t.Fatalf("a second pass on the same head woke again: %+v", th.Feed.Queue)
		}
	})
	t.Run("pass with an ask does not wake", func(t *testing.T) {
		th := withAsk(open(t, ChecksPending))
		th, res := train(t, th, pass("train-1"))
		if wakes(res) {
			t.Fatalf("pass with an open ask woke: %+v", th.Feed.Queue)
		}
	})
	t.Run("left out wakes once per head", func(t *testing.T) {
		th := open(t, ChecksPending)
		th, res := train(t, th, left("train-1"))
		if n := queued(t, th, "train:"+th.Changes[0].ID); n.Urgency != Wake || !wakes(res) {
			t.Fatalf("first left-out: %+v wakes=%v", n, wakes(res))
		}
		th, res = train(t, th, left("train-2"))
		if n := queued(t, th, "train:"+th.Changes[0].ID); n.Urgency != Next || wakes(res) {
			t.Fatalf("second left-out on the same head: %+v wakes=%v", n, wakes(res))
		}
	})
	t.Run("left out with an ask open does not wake", func(t *testing.T) {
		th := withAsk(open(t, ChecksPending))
		if _, res := train(t, th, left("train-1")); wakes(res) {
			t.Fatal("left-out woke while a merge ask will tell the conflict")
		}
	})
	t.Run("left out after a conflict fact does not wake", func(t *testing.T) {
		th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksPending, Head: head, Conflict: true}, ct0)
		if _, res := train(t, th, left("train-1")); wakes(res) {
			t.Fatal("left-out woke after the conflict fact told the agent")
		}
	})
	t.Run("left out after the agent moved on does not wake", func(t *testing.T) {
		th := open(t, ChecksPending)
		th.Changes[0].Revisions = append(th.Changes[0].Revisions, Revision{ID: "ccc3333dddd4444", By: ByAgent, At: ct0})
		if _, res := train(t, th, left("train-1")); wakes(res) {
			t.Fatal("left-out woke after the agent had a newer revision")
		}
	})
}

func failed(checks Checks) []string {
	if checks == ChecksFail {
		return []string{"test"}
	}
	return nil
}
