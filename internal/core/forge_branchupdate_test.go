package core

import (
	"strings"
	"testing"
	"time"
)

func stalePRThread(t *testing.T, url, head, mainSHA string, now time.Time) *Thread {
	t.Helper()
	t0 := now.Add(-10 * time.Minute)
	mainAt := now.Add(-2 * time.Minute)
	ciAt := now.Add(-5 * time.Minute)
	th := &Thread{ID: "t_bu", Title: "Fix", Cwd: "/w/app", CreatedAt: t0, UpdatedAt: t0}
	th, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
		Args: PR{
			URL: url, Repo: "acme/app", Number: 42, State: PROpen,
			Checks: ChecksPass, MergeState: "CLEAN", Head: head, Base: "main",
			Main: mainSHA, MainAt: &mainAt, CIAt: &ciAt, CheckedAt: &now,
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: FromAgent, Kind: KindChangeRequest, Thread: th.ID,
		Args: ChangeRequest{
			ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge,
			Settle: true, SettleAuto: true,
			Args: map[string]any{"pr": url, "head": head},
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func TestBranchUpdateRebindsAskAndPreservesSettle(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		oldHead = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		newHead = "2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	th := stalePRThread(t, url, oldHead, mainSHA, now)
	if len(th.Decisions) != 1 || th.Changes[0].SettleOnLand == nil {
		t.Fatalf("setup: decisions=%d settle=%+v", len(th.Decisions), th.Changes[0].SettleOnLand)
	}

	// Start marks in-flight and makes the ask self-merging / Waiting.
	th, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !th.Changes[0].UpdatingBranch(oldHead) {
		t.Fatalf("not marked updating: %+v", th.Changes[0].BranchUpdate)
	}
	if a := ComputeWith(th, &View{SeenAt: now.Add(time.Hour)}, now.Add(time.Second), acmeOn); a.State != Waiting || !strings.Contains(a.Reason, "Updating #42 with main") {
		t.Fatalf("while updating: attention %+v", a)
	}

	// Done rebinds the merge ask head to newHead and moves it to HeldAsks.
	t2 := now.Add(2 * time.Second)
	th, _, res, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, NewHead: newHead, Main: mainSHA, Phase: BranchUpdateDone},
	}, t2)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 0 || len(th.HeldAsks) != 1 {
		t.Fatalf("decisions=%d held=%d, want 0 and 1", len(th.Decisions), len(th.HeldAsks))
	}
	if got := str(th.HeldAsks[0].Effect.Args["head"]); got != newHead {
		t.Fatalf("held ask head = %q, want %q", got, newHead)
	}
	if th.Changes[0].SettleOnLand == nil {
		t.Fatal("SettleOnLand dropped on branch update")
	}
	if th.Changes[0].PR.Head != newHead || th.Changes[0].PR.Checks != ChecksPending {
		t.Fatalf("PR not updated: %+v", th.Changes[0].PR)
	}
	if th.Changes[0].BranchUpdate == nil || th.Changes[0].BranchUpdate.Count != 1 || th.Changes[0].BranchUpdate.From != "" || th.Changes[0].BranchUpdate.Head != newHead {
		t.Fatalf("BranchUpdate = %+v", th.Changes[0].BranchUpdate)
	}
	if wakes(res) {
		t.Fatalf("branch update woke agent: %+v", res.Effects)
	}

	// Fresh CI passes on newHead: ask opens and is auto-mergeable.
	t3 := now.Add(5 * time.Minute)
	mainAt := now.Add(-2 * time.Minute)
	ciAt := now.Add(3 * time.Minute)
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
		Args: PR{
			URL: url, Repo: "acme/app", Number: 42, State: PROpen,
			Checks: ChecksPass, MergeState: "CLEAN", Head: newHead, Base: "main",
			Main: mainSHA, MainAt: &mainAt, CIAt: &ciAt, CheckedAt: &t3,
		},
	}, t3)
	if err != nil {
		t.Fatal(err)
	}
	if asks := AutoMergeAsks(th); len(asks) != 1 || asks[0].Repo != "acme/app" {
		t.Fatalf("AutoMergeAsks = %+v, want 1", asks)
	}
}

func TestBranchUpdateSurvivesConcurrentPollRace(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		oldHead = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		newHead = "2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	th := stalePRThread(t, url, oldHead, mainSHA, now)

	th, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}

	// Poller observes newHead before BranchUpdateDone arrives.
	tPoll := now.Add(2 * time.Second)
	th, _, res, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
		Args: PR{
			URL: url, Repo: "acme/app", Number: 42, State: PROpen,
			Checks: ChecksPending, MergeState: "UNKNOWN", Head: newHead, Base: "main",
			ChecksDone: 1, ChecksTotal: 3, CheckedAt: &tPoll,
		},
	}, tPoll)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.HeldAsks) != 1 || th.Changes[0].SettleOnLand == nil || wakes(res) {
		t.Fatalf("concurrent poll closed ask: held=%d dec=%d settle=%+v wakes=%v", len(th.HeldAsks), len(th.Decisions), th.Changes[0].SettleOnLand, wakes(res))
	}

	// BranchUpdateDone arrives: rebinds held ask and preserves poller's ChecksDone=1/3.
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, NewHead: newHead, Main: mainSHA, Phase: BranchUpdateDone},
	}, now.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(th.HeldAsks) != 1 || str(th.HeldAsks[0].Effect.Args["head"]) != newHead {
		t.Fatalf("held ask not rebound: %+v", th.HeldAsks)
	}
	if th.Changes[0].PR.ChecksDone != 1 || th.Changes[0].PR.ChecksTotal != 3 {
		t.Fatalf("poller snapshot overwritten: %+v", th.Changes[0].PR)
	}
}

func TestBranchUpdateConflictClosesAskAndWakesAgent(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		oldHead = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	th := stalePRThread(t, url, oldHead, mainSHA, now)

	th, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	th, _, res, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateConflict},
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 0 || len(th.HeldAsks) != 0 {
		t.Fatalf("ask stayed open on conflict: dec=%d held=%d", len(th.Decisions), len(th.HeldAsks))
	}
	if th.Changes[0].SettleOnLand != nil {
		t.Fatal("SettleOnLand stayed after conflict")
	}
	if !th.Changes[0].PR.Conflict || !wakes(res) {
		t.Fatalf("conflict=%v wakes=%v", th.Changes[0].PR.Conflict, wakes(res))
	}
}

func TestBranchUpdateCapAndResetOnOutsidePush(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)
	heads := []string{
		"1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"3333333ccccccccccccccccccccccccccccccccc",
		"4444444ddddddddddddddddddddddddddddddddd",
		"5555555eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
	}
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	th := stalePRThread(t, url, heads[0], mainSHA, now)

	for i := range MaxBranchUpdates {
		t1 := now.Add(time.Duration(i*10+1) * time.Minute)
		var err error
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: heads[i], Main: mainSHA, Phase: BranchUpdateStart},
		}, t1)
		if err != nil {
			t.Fatalf("step %d start: %v", i, err)
		}
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: heads[i], NewHead: heads[i+1], Main: mainSHA, Phase: BranchUpdateDone},
		}, t1.Add(time.Second))
		if err != nil {
			t.Fatalf("step %d done: %v", i, err)
		}
		// CI finishes on heads[i+1], still stale against a newer main.
		mainAt := t1.Add(5 * time.Minute)
		ciAt := t1.Add(2 * time.Minute)
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
			Args: PR{
				URL: url, Repo: "acme/app", Number: 42, State: PROpen,
				Checks: ChecksPass, MergeState: "CLEAN", Head: heads[i+1], Base: "main",
				Main: mainSHA, MainAt: &mainAt, CIAt: &ciAt, CheckedAt: &mainAt,
			},
		}, mainAt)
		if err != nil {
			t.Fatalf("step %d observe: %v", i, err)
		}
	}

	// Past MaxBranchUpdates: start is rejected.
	if _, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: heads[MaxBranchUpdates], Main: mainSHA, Phase: BranchUpdateStart},
	}, now.Add(time.Hour)); err == nil {
		t.Fatal("expected start past MaxBranchUpdates to be rejected")
	}

	// An outside push resets the counter.
	tPush := now.Add(2 * time.Hour)
	th, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
		Args: PR{
			URL: url, Repo: "acme/app", Number: 42, State: PROpen,
			Checks: ChecksPending, MergeState: "CLEAN", Head: heads[4], Base: "main", CheckedAt: &tPush,
		},
	}, tPush)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].BranchUpdate != nil {
		t.Fatalf("outside push did not reset BranchUpdate: %+v", th.Changes[0].BranchUpdate)
	}
}

func TestBranchUpdateTimeoutAndQueueAttention(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		oldHead = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	th := stalePRThread(t, url, oldHead, mainSHA, now)

	// Queued behind #10: Waiting when auto-merge is on, Asking when off.
	th, _, _, err := Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, After: 10, Phase: BranchUpdateQueue},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if a := ComputeWith(th, &View{SeenAt: now.Add(time.Hour)}, now.Add(time.Second), acmeOn); a.State != Waiting || !strings.Contains(a.Reason, "after #10") {
		t.Fatalf("queued attention (auto-merge on): %+v", a)
	}
	if a := ComputeWith(th, &View{SeenAt: now.Add(time.Hour)}, now.Add(time.Second), func(string) bool { return false }); a.State != Asking || a.Section != NeedsYou {
		t.Fatalf("queued attention (auto-merge off): %+v", a)
	}

	// Start in-flight, then expire via NextCheck + KindClock.
	tStart := now.Add(2 * time.Second)
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
		Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
	}, tStart)
	if err != nil {
		t.Fatal(err)
	}
	chk := NextCheck(th, &View{}, tStart)
	if chk == nil || !chk.Equal(tStart.Add(BranchUpdateTimeout)) {
		t.Fatalf("NextCheck = %v, want %v", chk, tStart.Add(BranchUpdateTimeout))
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsHost), Kind: KindClock, Thread: th.ID}, *chk)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].UpdatingBranch("") {
		t.Fatalf("expired in-flight update was not cleared: %+v", th.Changes[0].BranchUpdate)
	}
}

func TestStaleAutoMergeAsksFilters(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		head    = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	base := stalePRThread(t, url, head, mainSHA, now)
	if got := StaleAutoMergeAsks(base); len(got) != 1 || got[0].Number != 42 {
		t.Fatalf("eligible stale ask: %+v", got)
	}
	// SPEC V0.automerge-noci-and-running: a running thread or background task
	// still qualifies for stale-branch update on its explicit head-bound ask.
	for name, mut := range map[string]func(*Thread){
		"running":         func(th *Thread) { th.Running = true; th.RunStartedAt = &now },
		"background task": func(th *Thread) { th.Tasks = []Task{{ID: "k1", Status: TaskRunning}} },
	} {
		th := CloneThread(base)
		mut(th)
		if got := StaleAutoMergeAsks(th); len(got) != 1 || got[0].Number != 42 {
			t.Errorf("%s: StaleAutoMergeAsks = %+v, want 1 eligible stale ask", name, got)
		}
	}
	cases := map[string]func(*Thread){
		"sensitive":    func(th *Thread) { th.Changes[0].PR.Sensitive = true },
		"stacked":      func(th *Thread) { th.Changes[0].PR.Stacked = true },
		"baseOpen":     func(th *Thread) { th.Changes[0].PR.BaseOpen = 11 },
		"missingScope": func(th *Thread) { th.Changes[0].PR.MissingScope = "workflow" },
		"mainUnread":   func(th *Thread) { th.Changes[0].PR.Main = ""; th.Changes[0].PR.MainUnread = true },
		"freshCI":      func(th *Thread) { t := now; th.Changes[0].PR.CIAt = &t },
		"inMerge":      func(th *Thread) { th.Changes[0].Merging = &Merging{Head: head, At: now} },
		"conflict":     func(th *Thread) { th.Changes[0].PR.Conflict = true },
	}
	for name, mut := range cases {
		th := CloneThread(base)
		mut(th)
		if got := StaleAutoMergeAsks(th); len(got) != 0 {
			t.Errorf("%s: StaleAutoMergeAsks = %+v, want empty", name, got)
		}
	}
}

// SPEC 8.4: an accepted async branch update rebinds the merge ask as soon as
// the PR poller observes the new merge commit (whether before or after
// BranchUpdateAccepted arrives) and expires after BranchUpdateAcceptedTimeout
// if no new head appears.
func TestBranchUpdateAcceptedRebindsAndExpires(t *testing.T) {
	t.Parallel()
	const (
		url     = "https://github.com/acme/app/pull/42"
		oldHead = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		newHead = "2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	)

	t.Run("rebinds when poll observes new head after accepted", func(t *testing.T) {
		now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
		th := stalePRThread(t, url, oldHead, mainSHA, now)
		var err error
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
		}, now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		tAcc := now.Add(2 * time.Second)
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateAccepted},
		}, tAcc)
		if err != nil {
			t.Fatal(err)
		}
		if !th.Changes[0].BranchUpdate.Accepted {
			t.Fatalf("Accepted not set: %+v", th.Changes[0].BranchUpdate)
		}
		if chk := NextCheck(th, &View{}, tAcc); chk == nil || !chk.Equal(tAcc.Add(BranchUpdateAcceptedTimeout)) {
			t.Fatalf("NextCheck = %v, want %v", chk, tAcc.Add(BranchUpdateAcceptedTimeout))
		}

		// Poll observes the async merge commit 100s later.
		tPoll := tAcc.Add(100 * time.Second)
		var res Result
		th, _, res, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
			Args: PR{
				URL: url, Repo: "acme/app", Number: 42, State: PROpen,
				Checks: ChecksPending, MergeState: "UNKNOWN", Head: newHead, Base: "main",
				ChecksDone: 0, ChecksTotal: 2, CheckedAt: &tPoll,
			},
		}, tPoll)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.HeldAsks) != 1 || str(th.HeldAsks[0].Effect.Args["head"]) != newHead {
			t.Fatalf("ask not rebound: dec=%d held=%+v", len(th.Decisions), th.HeldAsks)
		}
		if th.Changes[0].SettleOnLand == nil || wakes(res) {
			t.Fatalf("settle=%+v wakes=%v", th.Changes[0].SettleOnLand, wakes(res))
		}
		u := th.Changes[0].BranchUpdate
		if u == nil || u.From != "" || u.Accepted || u.Head != newHead || u.Count != 1 {
			t.Fatalf("BranchUpdate after rebind = %+v", u)
		}
	})

	t.Run("rebinds immediately if poll already observed new head before accepted", func(t *testing.T) {
		now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
		th := stalePRThread(t, url, oldHead, mainSHA, now)
		var err error
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
		}, now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		tPoll := now.Add(2 * time.Second)
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID,
			Args: PR{
				URL: url, Repo: "acme/app", Number: 42, State: PROpen,
				Checks: ChecksPending, MergeState: "UNKNOWN", Head: newHead, Base: "main",
				ChecksDone: 1, ChecksTotal: 3, CheckedAt: &tPoll,
			},
		}, tPoll)
		if err != nil {
			t.Fatal(err)
		}
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateAccepted},
		}, now.Add(3*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if len(th.HeldAsks) != 1 || str(th.HeldAsks[0].Effect.Args["head"]) != newHead {
			t.Fatalf("ask not rebound immediately on accepted: dec=%d held=%+v", len(th.Decisions), th.HeldAsks)
		}
		if th.Changes[0].PR.ChecksDone != 1 || th.Changes[0].PR.ChecksTotal != 3 {
			t.Fatalf("poller snapshot overwritten: %+v", th.Changes[0].PR)
		}
	})

	t.Run("expires cleanly if head never moves", func(t *testing.T) {
		now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
		th := stalePRThread(t, url, oldHead, mainSHA, now)
		var err error
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateStart},
		}, now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		tAcc := now.Add(2 * time.Second)
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindBranchUpdate, Thread: th.ID,
			Args: BranchUpdateArgs{PR: url, OldHead: oldHead, Main: mainSHA, Phase: BranchUpdateAccepted},
		}, tAcc)
		if err != nil {
			t.Fatal(err)
		}
		th, _, _, err = Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindClock, Thread: th.ID,
		}, tAcc.Add(BranchUpdateAcceptedTimeout))
		if err != nil {
			t.Fatal(err)
		}
		if th.Changes[0].UpdatingBranch("") || len(th.Decisions) != 1 {
			t.Fatalf("after expiry: bu=%+v dec=%d", th.Changes[0].BranchUpdate, len(th.Decisions))
		}
	})
}
