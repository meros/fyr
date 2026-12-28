package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// V0.workspace-deps-watch: GoalDep CRUD, workspace membership checks, cycle
// rejection (self, 2-node, 3-node), and Follow CondAfter clears on remove,
// thread leave, finish, and delete.
func TestGoalDepCycleAndClearFollow(t *testing.T) {
	t.Parallel()
	thA := &Thread{ID: "t_a", ProjectID: "p_wm", Changes: []Change{{ID: "c_a", Key: "wm:a", Title: "WM A", Branch: "feat/a", Phase: PhaseReview}}}
	thB := &Thread{ID: "t_b", ProjectID: "p_bar", Changes: []Change{{ID: "c_b", Key: "bar:b", Title: "Bar B", Branch: "feat/b", Phase: PhaseReview}}}
	thC := &Thread{ID: "t_c", ProjectID: "p_cfg", Changes: []Change{{ID: "c_c", Key: "cfg:c", Title: "Cfg C", Branch: "feat/c", Phase: PhaseReview}}}
	thOut := &Thread{ID: "t_out", Changes: []Change{{ID: "c_out", Key: "out", Title: "Out", Phase: PhaseReview}}}
	env := GoalEnv{
		Projects: map[string]*Project{
			"p_wm":  {ID: "p_wm", Name: "acme-wm"},
			"p_bar": {ID: "p_bar", Name: "acme-bar"},
			"p_cfg": {ID: "p_cfg", Name: "acme-host-config"},
		},
		Look: func(id string) *GoalThread {
			for _, th := range []*Thread{thA, thB, thC, thOut} {
				if th.ID == id {
					return &GoalThread{T: th}
				}
			}
			return nil
		},
	}
	gs := map[string]*Goal{
		"goal_1": {ID: "goal_1", Title: "Protocol v1", Threads: []string{"t_a", "t_b", "t_c"}, CreatedAt: ct0},
	}
	apply := func(src Source, kind string, args Args) (Result, error) {
		wrote, res, err := ReduceGoal(gs, env, nil, Input{Source: src, Kind: kind, Args: args}, ct0)
		if err == nil {
			for id, g := range wrote {
				if g == nil {
					delete(gs, id)
				} else {
					gs[id] = g
				}
			}
		}
		return res, err
	}

	// Non-member thread rejected.
	if _, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_b", "fromChange": "c_b", "afterThread": "t_out", "afterChange": "c_out",
	}); err == nil || !strings.Contains(err.Error(), "not in this workspace") {
		t.Fatalf("non-member should be rejected, got: %v", err)
	}

	// Self-cycle rejected.
	if _, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_a", "fromChange": "c_a", "afterThread": "t_a", "afterChange": "c_a",
	}); err == nil || !strings.Contains(err.Error(), "depend on itself") {
		t.Fatalf("self-dep should be rejected, got: %v", err)
	}

	// Add B -> A (B waits for A) and C -> B (C waits for B).
	if _, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_b", "fromChange": "bar:b", "afterThread": "t_a", "afterChange": "wm:a",
	}); err != nil {
		t.Fatalf("add B->A: %v", err)
	}
	if _, err := apply(FromOwner, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_c", "fromChange": "c_c", "afterThread": "t_b", "afterChange": "c_b",
	}); err != nil {
		t.Fatalf("add C->B: %v", err)
	}
	// Duplicate add is idempotent.
	if _, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_b", "fromChange": "c_b", "afterThread": "t_a", "afterChange": "c_a",
	}); err != nil {
		t.Fatalf("dup B->A: %v", err)
	}
	if len(gs["goal_1"].Deps) != 2 {
		t.Fatalf("expected 2 canonical deps, got %+v", gs["goal_1"].Deps)
	}

	// Direct 2-node cycle A -> B rejected.
	if _, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_a", "fromChange": "c_a", "afterThread": "t_b", "afterChange": "c_b",
	}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("2-node cycle should be rejected, got: %v", err)
	}

	// Transitive 3-node cycle A -> C (since C -> B -> A) rejected.
	if _, err := apply(FromOwner, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_a", "fromChange": "c_a", "afterThread": "t_c", "afterChange": "c_c",
	}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("3-node cycle should be rejected, got: %v", err)
	}

	// Remove C -> B emits Follow clearing CondAfter on t_c/c_c.
	res, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_c", "fromChange": "c_c", "afterThread": "t_b", "afterChange": "c_b", "remove": true,
	})
	if err != nil {
		t.Fatalf("remove C->B: %v", err)
	}
	if len(res.Follow) != 1 || res.Follow[0].Kind != KindAfterObserved || res.Follow[0].Thread != "t_c" || !res.Follow[0].Args.(AfterObservedArgs).Clear {
		t.Fatalf("expected Follow clear for t_c/c_c, got %+v", res.Follow)
	}

	// Finish workspace emits Follow clearing CondAfter on remaining From (t_b/c_b).
	res, err = apply(FromOwner, KindGoalFinish, Args{"id": "goal_1"})
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if len(res.Follow) != 1 || res.Follow[0].Kind != KindAfterObserved || res.Follow[0].Thread != "t_b" || !res.Follow[0].Args.(AfterObservedArgs).Clear {
		t.Fatalf("finish should clear CondAfter on t_b/c_b, got %+v", res.Follow)
	}

	// Adding dep on finished workspace rejected.
	if _, err := apply(FromAgent, KindGoalDep, Args{
		"id": "goal_1", "fromThread": "t_c", "fromChange": "c_c", "afterThread": "t_b", "afterChange": "c_b",
	}); err == nil {
		t.Fatal("dep on finished workspace must be rejected")
	}

	// Reopen and remove thread t_b -> prunes dep and emits Follow clear for t_b/c_b.
	if _, err := apply(FromOwner, KindGoalReopen, Args{"id": "goal_1"}); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	res, err = apply(FromOwner, KindGoalThreads, Args{"id": "goal_1", "remove": []any{"t_b"}})
	if err != nil {
		t.Fatalf("remove thread: %v", err)
	}
	if len(gs["goal_1"].Deps) != 0 {
		t.Fatalf("deps touching removed thread should be pruned: %+v", gs["goal_1"].Deps)
	}
	if !slices.ContainsFunc(res.Follow, func(in Input) bool {
		a, ok := in.Args.(AfterObservedArgs)
		return in.Kind == KindAfterObserved && in.Thread == "t_b" && ok && a.Change == "c_b" && a.Clear
	}) {
		t.Fatalf("expected CondAfter clear Follow on removed thread, got %+v", res.Follow)
	}
}

// V0.workspace-deps-watch: transitive chain (A -> B -> C where B landed
// out-of-band while A is open), fan-in (C waits on A & B; A landing does not
// unblock C), agent self-attested landed does NOT unblock, and upstream
// abandoned/reverted/missing -> CondFail.
func TestGoalAfterUpdatesTransitiveFanInAndPredicate(t *testing.T) {
	t.Parallel()
	mkPR := func(repo string, num int, st PRState, sha string) *PR {
		return &PR{URL: "https://github.com/" + repo + "/pull/" + string(rune('0'+num)), Repo: repo, Number: num, State: st, Checks: ChecksPass, MergeState: "CLEAN", Head: "head111", MergeSHA: sha}
	}
	thA := &Thread{ID: "t_a", ProjectID: "p_wm", Changes: []Change{{ID: "c_a", Title: "WM proto", Phase: PhaseReview, PhaseBy: ByObserved, PR: mkPR("acme/acme-wm", 1, PROpen, "")}}}
	thB := &Thread{ID: "t_b", ProjectID: "p_bar", Changes: []Change{{ID: "c_b", Title: "Bar proto", Phase: PhaseLanded, PhaseBy: ByObserved, PR: mkPR("acme/acme-bar", 2, PRMerged, "shaB222")}}}
	thC := &Thread{ID: "t_c", ProjectID: "p_cfg", Changes: []Change{{ID: "c_c", Title: "Host config", Phase: PhaseReview, PhaseBy: ByObserved, PR: mkPR("acme/acme-host-config", 3, PROpen, "")}}}
	thD := &Thread{ID: "t_d", ProjectID: "p_wm", Changes: []Change{{ID: "c_d", Title: "Extra dep", Phase: PhaseReview, PhaseBy: ByObserved, PR: mkPR("acme/acme-wm", 4, PROpen, "")}}}

	env := GoalEnv{
		Projects: map[string]*Project{
			"p_wm":  {ID: "p_wm", Name: "acme-wm"},
			"p_bar": {ID: "p_bar", Name: "acme-bar"},
			"p_cfg": {ID: "p_cfg", Name: "acme-host-config"},
		},
		Look: func(id string) *GoalThread {
			for _, th := range []*Thread{thA, thB, thC, thD} {
				if th.ID == id {
					return &GoalThread{T: th}
				}
			}
			return nil
		},
	}

	// 1. Transitive chain: C -> B -> A. B already landed out-of-band, but A is still open.
	// C MUST stay CondPending waiting for A!
	g := &Goal{
		ID:      "goal_1",
		Threads: []string{"t_a", "t_b", "t_c", "t_d"},
		Deps: []GoalDep{
			{From: ChangeRef{"t_b", "c_b"}, After: ChangeRef{"t_a", "c_a"}},
			{From: ChangeRef{"t_c", "c_c"}, After: ChangeRef{"t_b", "c_b"}},
		},
	}
	ups := GoalAfterUpdates(g, env)
	if len(ups) != 1 || ups[0].Thread != "t_c" {
		t.Fatalf("expected 1 update for t_c, got %+v", ups)
	}
	a := ups[0].Args.(AfterObservedArgs)
	if a.Status != CondPending || !strings.Contains(a.Reason, "acme-wm #1") {
		t.Fatalf("transitive C should wait for open A even though B landed: %+v", a)
	}

	// 2. Agent self-attested landed on A (PhaseBy == ByAgent, PR still OPEN) must NOT unblock C!
	thA.Changes[0].Phase = PhaseLanded
	thA.Changes[0].PhaseBy = ByAgent
	ups = GoalAfterUpdates(g, env)
	if len(ups) != 1 || ups[0].Args.(AfterObservedArgs).Status != CondPending {
		t.Fatalf("agent self-attested landed must NOT unblock downstream: %+v", ups)
	}

	// 3. Fan-in: C waits on both A (observed landed now) and D (still open).
	// A landing must NOT clobber D's wait!
	thA.Changes[0].Phase = PhaseLanded
	thA.Changes[0].PhaseBy = ByObserved
	thA.Changes[0].PR.State = PRMerged
	thA.Changes[0].PR.MergeSHA = "shaA111"
	g.Deps = append(g.Deps, GoalDep{From: ChangeRef{"t_c", "c_c"}, After: ChangeRef{"t_d", "c_d"}})
	ups = GoalAfterUpdates(g, env)
	if len(ups) != 1 {
		t.Fatalf("expected 1 aggregate update for t_c, got %+v", ups)
	}
	a = ups[0].Args.(AfterObservedArgs)
	if a.Status != CondPending || !strings.Contains(a.Reason, "acme-wm #4") {
		t.Fatalf("fan-in C must still wait for D after A landed: %+v", a)
	}

	// Apply CondPending to thC and verify GoalAfterUpdates is now idempotent (0 updates).
	setCondition(&thC.Changes[0], CondAfter, a.Status, a.Reason, ByObserved, ct0)
	if again := GoalAfterUpdates(g, env); len(again) != 0 {
		t.Fatalf("expected idempotent 0 updates, got %+v", again)
	}

	// 4. Upstream D closed unmerged / abandoned -> CondFail.
	thD.Changes[0].Phase = PhaseAbandoned
	thD.Changes[0].PR.State = PRClosed
	ups = GoalAfterUpdates(g, env)
	if len(ups) != 1 || ups[0].Args.(AfterObservedArgs).Status != CondFail || !strings.Contains(ups[0].Args.(AfterObservedArgs).Reason, "closed/reverted") {
		t.Fatalf("abandoned/closed upstream must produce CondFail: %+v", ups)
	}

	// 5. Upstream D reverted -> CondFail.
	thD.Changes[0].Phase = PhaseReverted
	thD.Changes[0].PR.State = PRMerged
	ups = GoalAfterUpdates(g, env)
	if len(ups) != 1 || ups[0].Args.(AfterObservedArgs).Status != CondFail {
		t.Fatalf("reverted upstream must produce CondFail: %+v", ups)
	}

	// 6. Upstream D observed landed -> all upstreams landed -> CondOK.
	thD.Changes[0].Phase = PhaseLanded
	thD.Changes[0].PhaseBy = ByObserved
	thD.Changes[0].PR.State = PRMerged
	ups = GoalAfterUpdates(g, env)
	if len(ups) != 1 || ups[0].Args.(AfterObservedArgs).Status != CondOK || ups[0].Args.(AfterObservedArgs).Reason != "" {
		t.Fatalf("all observed-landed upstreams must produce CondOK: %+v", ups)
	}
}

// V0.workspace-deps-watch: ALL 3 merge gates enforce CondAfter:
//  1. ChangeReady (and ChangeNeed / AutoMergeAsks)
//  2. mergeGate (pulls already-visible Merge Ask back into HeldAsks on CondPending,
//     re-opens on CondOK, closes with next-step on CondFail)
//  3. prGuard(merge=true) (blocks manual pr.merge and action.run on fyr.merge)
func TestCondAfterEnforcedInAllThreeMergeGates(t *testing.T) {
	t.Parallel()
	const prURL = "https://github.com/acme/acme-bar/pull/42"
	const head = "abcdef1234567890"
	th := &Thread{
		ID:         "t_bar",
		Title:      "Bar protocol",
		ActivityAt: ct0,
		MainChange: "c_bar",
		Changes: []Change{{
			ID:      "c_bar",
			Key:     "bar:proto",
			Kind:    KindCode,
			Title:   "Bar protocol",
			Phase:   PhaseReview,
			PhaseBy: ByObserved,
			PR: &PR{
				URL:        prURL,
				Repo:       "acme/acme-bar",
				Number:     42,
				State:      PROpen,
				Checks:     ChecksPass,
				MergeState: "CLEAN",
				Head:       head,
				CheckedAt:  &ct0,
			},
		}},
	}
	v := &View{User: Owner, Entity: "t_bar", SeenAt: ct0}
	syncBuiltins(&th.Changes[0])

	// Before CondAfter: PR is Ready, prGuard passes, and merge ask opens immediately in Decisions.
	if got := ChangeReady(&th.Changes[0], false); got != ReadyMerge {
		t.Fatalf("expected ReadyMerge before CondAfter, got %q", got)
	}
	if why := prGuard(true)(th, map[string]any{"pr": prURL, "head": head}); why != "" {
		t.Fatalf("expected prGuard pass before CondAfter, got %q", why)
	}
	step(t, th, v, Input{
		Source: FromAgent,
		Kind:   KindChangeRequest,
		Args:   ChangeRequest{ID: "d_merge", Change: "c_bar", Ask: AskMerge, Settle: true, Args: map[string]any{"pr": prURL, "head": head}},
	}, ct0)
	if len(th.Decisions) != 1 || len(th.HeldAsks) != 0 {
		t.Fatalf("merge ask should be visible in Decisions before CondAfter: decisions=%d held=%d", len(th.Decisions), len(th.HeldAsks))
	}
	if asks := AutoMergeAsks(th); len(asks) != 1 {
		t.Fatalf("expected 1 AutoMergeAsk before CondAfter, got %+v", asks)
	}

	// Host projects CondAfter = CondPending:
	// - Already-visible Merge Ask is AUTOMATICALLY pulled out of Decisions into HeldAsks!
	// - ChangeReady returns ""!
	// - prGuard(true), pr.merge, and action.run (fyr.merge) ALL refuse with k.Reason!
	step(t, th, v, Input{
		Source: Observer(ObsHost),
		Kind:   KindAfterObserved,
		Args:   AfterObservedArgs{Change: "c_bar", Status: CondPending, Reason: "Waiting for acme-wm #108"},
	}, ct0.Add(time.Second))

	if len(th.Decisions) != 0 || len(th.HeldAsks) != 1 {
		t.Fatalf("already-visible merge ask must be pulled into HeldAsks on CondPending: decisions=%d held=%d", len(th.Decisions), len(th.HeldAsks))
	}
	if got := ChangeReady(&th.Changes[0], false); got != "" {
		t.Fatalf("ChangeReady must be empty while CondAfter=pending, got %q", got)
	}
	if asks := AutoMergeAsks(th); len(asks) != 0 {
		t.Fatalf("AutoMergeAsks must be empty while CondAfter=pending, got %+v", asks)
	}
	if why := prGuard(true)(th, map[string]any{"pr": prURL, "head": head}); why != "Waiting for acme-wm #108" {
		t.Fatalf("prGuard(true) must refuse with CondAfter reason, got %q", why)
	}
	if why := OwnerCommands[FyrMerge].Available(th, v, ct0); why != "Waiting for acme-wm #108" {
		t.Fatalf("manual pr.merge must be unavailable with CondAfter reason, got %q", why)
	}
	h, _ := HolderOf(th, "c_bar")
	mergeOffer := h.Find("fyr.merge")
	if mergeOffer == nil {
		t.Fatal("expected builtin fyr.merge offer")
	}
	if why := h.Available(*mergeOffer); why != "Waiting for acme-wm #108" {
		t.Fatalf("action.run on fyr.merge must refuse with CondAfter reason, got %q", why)
	}
	if _, _, _, err := Reduce(th, v, Input{Source: FromOwner, Kind: KindActionPress, Args: Args{"on": "c_bar", "action": "fyr.merge", "digest": mergeOffer.Digest}}, ct0.Add(2*time.Second)); err == nil || !strings.Contains(err.Error(), "Waiting for acme-wm #108") {
		t.Fatalf("action.run press must fail with CondAfter reason, got %v", err)
	}

	// Host projects CondAfter = CondOK:
	// - Held Merge Ask automatically RE-OPENS into Decisions!
	// - ChangeReady returns ReadyMerge, prGuard passes, AutoMergeAsks returns 1!
	step(t, th, v, Input{
		Source: Observer(ObsHost),
		Kind:   KindAfterObserved,
		Args:   AfterObservedArgs{Change: "c_bar", Status: CondOK},
	}, ct0.Add(3*time.Second))

	if len(th.Decisions) != 1 || len(th.HeldAsks) != 0 {
		t.Fatalf("held merge ask must re-open on CondOK: decisions=%d held=%d", len(th.Decisions), len(th.HeldAsks))
	}
	if got := ChangeReady(&th.Changes[0], false); got != ReadyMerge {
		t.Fatalf("ChangeReady should return ReadyMerge on CondOK, got %q", got)
	}
	if why := prGuard(true)(th, map[string]any{"pr": prURL, "head": head}); why != "" {
		t.Fatalf("prGuard(true) should pass on CondOK, got %q", why)
	}

	// Host projects CondAfter = CondFail:
	// - Open merge ask closes via gateClose with dependency next step!
	// - ChangeReady is "" and prGuard(true) refuses!
	res := step(t, th, v, Input{
		Source: Observer(ObsHost),
		Kind:   KindAfterObserved,
		Args:   AfterObservedArgs{Change: "c_bar", Status: CondFail, Reason: "Upstream acme-wm #108 was closed/reverted"},
	}, ct0.Add(4*time.Second))
	if len(th.Decisions) != 0 || len(th.HeldAsks) != 0 {
		t.Fatalf("merge ask must close on CondFail: decisions=%d held=%d", len(th.Decisions), len(th.HeldAsks))
	}
	if got := ChangeReady(&th.Changes[0], false); got != "" {
		t.Fatalf("ChangeReady must be empty on CondFail, got %q", got)
	}
	if why := prGuard(true)(th, map[string]any{"pr": prURL, "head": head}); why != "Upstream acme-wm #108 was closed/reverted" {
		t.Fatalf("prGuard(true) must refuse on CondFail, got %q", why)
	}
	closedWithNext := false
	for _, ev := range res.Events {
		if ev.Type == "decision.closed" {
			d, _ := ev.Data.(map[string]any)
			if strings.Contains(str(d["next"]), "update or remove the dependency") {
				closedWithNext = true
			}
		}
	}
	if !closedWithNext {
		t.Fatalf("expected gateClose with dependency next step, events=%+v", res.Events)
	}

	// Clearing CondAfter unblocks ChangeReady and prGuard again.
	step(t, th, v, Input{
		Source: Observer(ObsHost),
		Kind:   KindAfterObserved,
		Args:   AfterObservedArgs{Change: "c_bar", Clear: true},
	}, ct0.Add(5*time.Second))
	if got := ChangeReady(&th.Changes[0], false); got != ReadyMerge {
		t.Fatalf("ChangeReady should recover after Clear, got %q", got)
	}
}

// V0.workspace-deps-watch: pure WhenDepLanded over Thread.DepLanded,
// squash-merge MergeSHA gating in ChangeLandedFact / GoalDepLandings, and
// [Fyr] wake notice containing project/repo, PR, and mergeSha.
func TestPureDepLandedWatchAndSquashSHASafety(t *testing.T) {
	t.Parallel()
	// 1. Squash-merge SHA safety on forge PR vs non-forge git merge.
	thUp := &Thread{
		ID:        "t_wm",
		ProjectID: "p_wm",
		Changes: []Change{
			{
				ID:      "c_pr",
				Title:   "WM PR",
				Phase:   PhaseLanded,
				PhaseBy: ByObserved,
				PR:      &PR{URL: "https://github.com/acme/acme-wm/pull/108", Repo: "acme/acme-wm", Number: 108, State: PRMerged, Head: "head111", MergeSHA: ""},
			},
			{
				ID:        "c_git",
				Title:     "Local git branch",
				Phase:     PhaseLanded,
				PhaseBy:   ByObserved,
				Revisions: []Revision{{ID: "githead999"}},
			},
		},
	}
	projs := map[string]*Project{"p_wm": {ID: "p_wm", Name: "acme-wm"}}
	// Forge PR merged without MergeSHA yet -> MUST wait (false).
	if _, ok := ChangeLandedFact("t_wm", thUp, &thUp.Changes[0], projs, ct0); ok {
		t.Fatal("forge PR without MergeSHA must NOT emit DepLandedFact yet")
	}
	// Non-forge change falls back to RecordHead.
	if f, ok := ChangeLandedFact("t_wm", thUp, &thUp.Changes[1], projs, ct0); !ok || f.MergeSHA != "githead999" {
		t.Fatalf("non-forge change should use RecordHead, got ok=%v fact=%+v", ok, f)
	}
	// Once MergeSHA is populated, forge PR emits DepLandedFact with PR.MergeSHA.
	thUp.Changes[0].PR.MergeSHA = "squashsha4567"
	fact, ok := ChangeLandedFact("t_wm", thUp, &thUp.Changes[0], projs, ct0)
	if !ok || fact.MergeSHA != "squashsha4567" || fact.PRNumber != 108 || fact.Project != "acme-wm" {
		t.Fatalf("unexpected forge DepLandedFact: ok=%v %+v", ok, fact)
	}

	// 2. Downstream thread arms WhenDepLanded BEFORE creating any change of its own.
	thDown := &Thread{ID: "t_cfg", Title: "Host config", ActivityAt: ct0}
	vDown := &View{User: Owner, Entity: "t_cfg", SeenAt: ct0}
	step(t, thDown, vDown, Input{
		Source: FromAgent,
		Kind:   KindRuleArm,
		Args: RuleArmArgs{
			ID:   "w_1",
			When: When{Kind: WhenDepLanded, Change: "t_wm/c_pr"},
			Then: "notify",
			Note: "Bump acme-wm input lockfile",
		},
	}, ct0)
	if FindRule(thDown, "w_1") == nil {
		t.Fatal("watch should stay armed before DepLanded arrives")
	}
	if FindRule(thDown, "w_1").About != "" {
		t.Fatalf("cross-thread watch About must be empty so EvalRules never drops it, got %q", FindRule(thDown, "w_1").About)
	}

	// 3. GoalDepLandings scans sibling watch even though g.Deps is empty and t_cfg has 0 changes!
	g := &Goal{ID: "goal_1", Threads: []string{"t_wm", "t_cfg"}}
	env := GoalEnv{
		Projects: projs,
		Look: func(id string) *GoalThread {
			if id == "t_wm" {
				return &GoalThread{T: thUp}
			}
			if id == "t_cfg" {
				return &GoalThread{T: thDown}
			}
			return nil
		},
	}
	ins := GoalDepLandings(g, env, ct0.Add(time.Second))
	if len(ins) != 1 || ins[0].Kind != KindDepLanded || ins[0].Thread != "t_cfg" {
		t.Fatalf("GoalDepLandings should find sibling watch with 0 deps/changes: %+v", ins)
	}

	// 4. Applying KindDepLanded fires the pure watch and queues a waking [Fyr] notice with project, repo, PR, and mergeSha.
	step(t, thDown, vDown, ins[0], ct0.Add(2*time.Second))
	if FindRule(thDown, "w_1") != nil {
		t.Fatal("one-shot changeLanded watch should disarm after firing")
	}
	if len(thDown.Feed.Queue) == 0 {
		t.Fatal("expected waking notice in Feed.Queue")
	}
	msg := thDown.Feed.Queue[0].What
	for _, want := range []string{"acme-wm", "acme/acme-wm", "PR #108", "https://github.com/acme/acme-wm/pull/108", "mergeSha squashsha4567", "Bump acme-wm input lockfile"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("wake notice missing %q: %q", want, msg)
		}
	}
	if thDown.Feed.Queue[0].Urgency != Wake {
		t.Fatalf("watch notice urgency = %s, want wake", thDown.Feed.Queue[0].Urgency)
	}
}
