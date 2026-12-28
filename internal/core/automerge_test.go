package core

import (
	"strings"
	"testing"
	"time"
)

// in a repo the owner opted in, Fyr itself approves an agent's merge
// ask once the PR is ready on the head the ask named. The approval is an
// observer's Input; the agent cannot send it, and the owner's setting is the
// host's (the engine's test covers it).

func greenPR(url, head string, at time.Time) Input {
	return Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: url, Repo: "acme/app", Number: 88, State: "OPEN", Checks: ChecksPass, MergeState: "CLEAN", Head: head, CheckedAt: &at}}
}

func autoIn(repo string) Input {
	return Input{Source: Observer(ObsHost), Kind: KindAutoMerge, Thread: "t1", Args: AutoMergeArgs{Decision: "d_merge", Repo: repo}}
}

func TestAutoMergeWaitsForGreenChecksOnTheAskedHead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)
	url := "https://github.com/acme/app/pull/88"
	th := askMerge(t, url, now) // checks pass, but the merge state is not read yet
	if got := AutoMergeAsks(th); len(got) != 0 {
		t.Fatalf("an ask whose PR is not ready is offered: %+v", got)
	}
	if _, _, _, err := Reduce(th, &View{}, autoIn("acme/app"), now); err == nil {
		t.Fatal("the reduce approved a PR that is not ready")
	}
	later := now.Add(time.Minute)
	th, _, _, err := Reduce(th, &View{}, greenPR(url, "fff0000aaaa1111", later), later)
	if err != nil {
		t.Fatal(err)
	}
	// a push closes the ask; nothing is left to approve
	if got := AutoMergeAsks(th); len(got) != 0 || len(th.Decisions) != 0 {
		t.Fatalf("a head pushed after the ask is offered: %+v %+v", got, th.Decisions)
	}
	if _, _, _, err := Reduce(th, &View{}, autoIn("acme/app"), later); err == nil || !strings.Contains(err.Error(), "no open decision") {
		t.Fatalf("a moved head: %v", err)
	}
}

func TestAutoMergeApprovesTheAskAndRunsTheBoundMerge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)
	url := "https://github.com/acme/app/pull/88"
	th := askMerge(t, url, now)
	later := now.Add(time.Minute)
	th, _, _, err := Reduce(th, &View{}, greenPR(url, "abc1234def5678", later), later)
	if err != nil {
		t.Fatal(err)
	}
	asks := AutoMergeAsks(th)
	if len(asks) != 1 || asks[0] != (AutoMergeArgs{Decision: "d_merge", Repo: "acme/app"}) {
		t.Fatalf("asks %+v", asks)
	}
	th, _, res, err := Reduce(th, &View{}, autoIn("acme/app"), later)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 0 {
		t.Fatalf("the ask is still open: %+v", th.Decisions)
	}
	d := closedEvent(res, "d_merge")
	if d == nil || d["auto"] != true || !strings.Contains(d["answer"].(string), "acme/app") {
		t.Fatalf("decision.closed %+v", res.Events)
	}
	if len(res.Effects) != 1 {
		t.Fatalf("effects %+v", res.Effects)
	}
	ef := res.Effects[0]
	if ef.Kind != EffectRun || !ef.Allow || ef.ByOwner || ef.AsRun().Request == nil || ef.AsRun().Request.Action != FyrMerge ||
		ef.AsRun().Request.Args["head"] != "abc1234def5678" || ef.AsRun().Request.Args["auto"] != "acme/app" {
		t.Fatalf("effect %+v %+v", ef, ef.AsRun().Request)
	}
	c := th.Changes[0]
	if c.AutoApproved == nil || c.AutoApproved.Repo != "acme/app" || c.AutoApproved.Head != "abc1234def5678" {
		t.Fatalf("the change does not say it was auto-approved: %+v", c.AutoApproved)
	}
	// The result names the setting, for the thread and the agent.
	th, _, res, err = Reduce(th, &View{}, Input{Source: FromEffect("fx1"), Kind: KindEffectResult, Thread: "t1",
		Args: EffectResult{Effect: ef, OK: true, Text: "merged"}}, later)
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for _, ev := range res.Events {
		if m, _ := ev.Data.(map[string]any); ev.Type == "effect.result" {
			line, _ = m["text"].(string)
		}
	}
	if !strings.Contains(line, "Auto-approved") || !strings.Contains(line, "acme/app") {
		t.Fatalf("result line %q", line)
	}
}

func TestOnlyAnObserverAutoApproves(t *testing.T) {
	now := time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)
	url := "https://github.com/acme/app/pull/88"
	th := askMerge(t, url, now)
	th, _, _, _ = Reduce(th, &View{}, greenPR(url, "abc1234def5678", now), now)
	for _, src := range []Source{FromAgent, FromOwner} {
		in := autoIn("acme/app")
		in.Source = src
		if _, _, _, err := Reduce(th, &View{}, in, now); err == nil {
			t.Fatalf("%s sent the auto-approval", src)
		}
	}
	if k := Kinds[KindAutoMergeSet]; k == nil || len(k.From) != 1 || k.From[0] != ByOwner {
		t.Fatalf("the setting is not the owner's alone: %+v", k)
	}
	if _, err := ReduceHost(Input{Source: FromAgent, Kind: KindAutoMergeSet, Args: Args{"repo": "acme/app", "on": true}}, now); err == nil {
		t.Fatal("an agent turned the setting on")
	}
	if _, err := ReduceHost(Input{Source: FromOwner, Kind: KindAutoMergeSet, Args: Args{"repo": "not a repo", "on": true}}, now); err == nil {
		t.Fatal("a bad repo name was accepted")
	}
}

// SPEC V0.102, V0.automerge-noci-and-running: an explicit head-bound merge ask
// auto-merges while the thread is running or has background tasks; a push that
// moves the head still closes the ask.
func TestAutoMergeProceedsWhileThreadRunsOrHasTasks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)
	url := "https://github.com/acme/app/pull/88"
	const head = "abc1234def5678"

	t.Run("running", func(t *testing.T) {
		th := askMerge(t, url, now)
		th, _, _, err := Reduce(th, &View{}, greenPR(url, head, now), now)
		if err != nil {
			t.Fatal(err)
		}
		th.Running = true
		th.RunStartedAt = &now
		asks := AutoMergeAsks(th)
		if len(asks) != 1 || asks[0] != (AutoMergeArgs{Decision: "d_merge", Repo: "acme/app"}) {
			t.Fatalf("AutoMergeAsks while running = %+v, want 1", asks)
		}
		th, _, res, err := Reduce(th, &View{}, autoIn("acme/app"), now)
		if err != nil {
			t.Fatalf("KindAutoMerge while running: %v", err)
		}
		if len(res.Effects) != 1 || res.Effects[0].AsRun().Request.Args["head"] != head {
			t.Fatalf("effects = %+v", res.Effects)
		}
		if vs := CheckThread(th, &View{}, now, acmeOn); len(vs) != 0 {
			t.Fatalf("invariants violated while running: %+v", vs)
		}
	})

	t.Run("background task", func(t *testing.T) {
		th := askMerge(t, url, now)
		th, _, _, err := Reduce(th, &View{}, greenPR(url, head, now), now)
		if err != nil {
			t.Fatal(err)
		}
		th.Tasks = []Task{{ID: "k1", Status: TaskRunning, Background: true, Type: "local_bash"}}
		asks := AutoMergeAsks(th)
		if len(asks) != 1 || asks[0] != (AutoMergeArgs{Decision: "d_merge", Repo: "acme/app"}) {
			t.Fatalf("AutoMergeAsks with running task = %+v, want 1", asks)
		}
		th, _, res, err := Reduce(th, &View{}, autoIn("acme/app"), now)
		if err != nil {
			t.Fatalf("KindAutoMerge with running task: %v", err)
		}
		if len(res.Effects) != 1 || res.Effects[0].AsRun().Request.Args["head"] != head {
			t.Fatalf("effects = %+v", res.Effects)
		}
		if vs := CheckThread(th, &View{}, now, acmeOn); len(vs) != 0 {
			t.Fatalf("invariants violated with running task: %+v", vs)
		}
	})

	t.Run("head moved while running invalidates ask", func(t *testing.T) {
		th := askMerge(t, url, now)
		th, _, _, err := Reduce(th, &View{}, greenPR(url, head, now), now)
		if err != nil {
			t.Fatal(err)
		}
		th.Running = true
		th.RunStartedAt = &now
		later := now.Add(time.Minute)
		th, _, _, err = Reduce(th, &View{}, greenPR(url, "fff0000aaaa1111", later), later)
		if err != nil {
			t.Fatal(err)
		}
		if got := AutoMergeAsks(th); len(got) != 0 || len(th.Decisions) != 0 {
			t.Fatalf("moved head while running still offered: %+v %+v", got, th.Decisions)
		}
	})
}

// SPEC V0.102, V0.112, V0.automerge-noci-and-running: confirmed no-CI repos
// (ChecksNone) auto-merge when opted in, while ChecksPending still waits and
// core.Ready stays empty for ChecksNone.
func TestAutoMergeConfirmedNoCIRepo(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)
	const head = "abc1234def5678"
	url := "https://github.com/acme/infra/pull/12"
	infraOn := func(repo string) bool { return RepoKey(repo) == "acme/infra" }
	off := func(string) bool { return false }

	makeNoCI := func(t *testing.T, mut func(*PR)) *Thread {
		t.Helper()
		p := PR{
			URL: url, Repo: "acme/infra", Number: 12, State: PROpen,
			Checks: ChecksNone, MergeState: "CLEAN", Head: head, CheckedAt: &now,
		}
		if mut != nil {
			mut(&p)
		}
		th := &Thread{ID: "t_noci", Title: "Infra", Cwd: "/w/infra", CreatedAt: now, UpdatedAt: now}
		th, _, _, err := Reduce(th, &View{}, Input{
			Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: th.ID, Args: p,
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		th.Decisions = []Decision{{
			ID: "d_merge", Kind: DecisionEffect, CreatedAt: now,
			Effect: &EffectReq{Action: FyrMerge, Args: map[string]any{"pr": url, "head": head, "change": th.Changes[0].ID}},
		}}
		return th
	}

	for _, ms := range []string{"CLEAN", "HAS_HOOKS"} {
		th := makeNoCI(t, func(p *PR) { p.MergeState = ms })
		if got := Ready(th.Changes[0].PR, false); got != "" {
			t.Fatalf("%s: Ready(ChecksNone) = %q, want empty", ms, got)
		}
		if got := CIStale(&th.Changes[0]); got != "" {
			t.Fatalf("%s: CIStale(ChecksNone) = %q, want empty", ms, got)
		}
		asks := AutoMergeAsks(th)
		if len(asks) != 1 || asks[0] != (AutoMergeArgs{Decision: "d_merge", Repo: "acme/infra"}) {
			t.Fatalf("%s: AutoMergeAsks = %+v, want 1", ms, asks)
		}
		if !selfMerges(th, th.Decisions[0], infraOn) {
			t.Fatalf("%s: selfMerges = false, want true", ms)
		}
		if selfMerges(th, th.Decisions[0], off) {
			t.Fatalf("%s: selfMerges when repo off = true, want false", ms)
		}
		if got := ownerAsks(th, infraOn); len(got) != 0 {
			t.Fatalf("%s: ownerAsks = %+v, want empty", ms, got)
		}
		if !PushQuiet(th, Asking, infraOn) {
			t.Fatalf("%s: PushQuiet(Asking) = false, want true", ms)
		}
		if PushQuiet(th, Asking, off) {
			t.Fatalf("%s: PushQuiet(Asking, off) = true, want false", ms)
		}
		if vs := CheckThread(th, &View{}, now, infraOn); len(vs) != 0 {
			t.Fatalf("%s: invariants violated: %+v", ms, vs)
		}
		th2, _, res, err := Reduce(th, &View{}, Input{
			Source: Observer(ObsHost), Kind: KindAutoMerge, Thread: th.ID,
			Args: AutoMergeArgs{Decision: "d_merge", Repo: "acme/infra"},
		}, now)
		if err != nil {
			t.Fatalf("%s: KindAutoMerge: %v", ms, err)
		}
		if len(res.Effects) != 1 || res.Effects[0].AsRun().Request.Args["auto"] != "acme/infra" {
			t.Fatalf("%s: effects = %+v", ms, res.Effects)
		}
		if vs := CheckThread(th2, &View{}, now, infraOn); len(vs) != 0 {
			t.Fatalf("%s: invariants after auto-merge: %+v", ms, vs)
		}
	}

	blocked := map[string]func(*Thread){
		"checks pending (V0.112)": func(th *Thread) { th.Changes[0].PR.Checks = ChecksPending },
		"checks unset":            func(th *Thread) { th.Changes[0].PR.Checks = "" },
		"checks fail":             func(th *Thread) { th.Changes[0].PR.Checks = ChecksFail },
		"closed":                  func(th *Thread) { th.Changes[0].PR.State = PRClosed },
		"draft":                   func(th *Thread) { th.Changes[0].PR.Draft = true },
		"conflict":                func(th *Thread) { th.Changes[0].PR.Conflict = true },
		"mergeState BLOCKED":      func(th *Thread) { th.Changes[0].PR.MergeState = "BLOCKED" },
		"mergeState BEHIND":       func(th *Thread) { th.Changes[0].PR.MergeState = "BEHIND" },
		"mergeState UNKNOWN":      func(th *Thread) { th.Changes[0].PR.MergeState = "UNKNOWN" },
		"mergeState empty":        func(th *Thread) { th.Changes[0].PR.MergeState = "" },
		"github autoMerge":        func(th *Thread) { th.Changes[0].PR.AutoMerge = true },
		"sensitive label":         func(th *Thread) { th.Changes[0].PR.Sensitive = true },
		"sensitive arg":           func(th *Thread) { th.Decisions[0].Effect.Args["sensitive"] = "prod" },
		"missing workflow scope":  func(th *Thread) { th.Changes[0].PR.MissingScope = "workflow" },
		"head mismatch":           func(th *Thread) { th.Changes[0].PR.Head = "fff0000aaaa1111" },
		"condAfter pending": func(th *Thread) {
			setCondition(&th.Changes[0], CondAfter, CondPending, "waiting on upstream", ByObserved, now)
		},
	}
	for name, mut := range blocked {
		th := makeNoCI(t, nil)
		mut(th)
		if got := AutoMergeAsks(th); len(got) != 0 {
			t.Errorf("%s: AutoMergeAsks = %+v, want empty", name, got)
		}
		if selfMerges(th, th.Decisions[0], infraOn) {
			t.Errorf("%s: selfMerges = true, want false", name)
		}
	}
}

// SPEC V0.102, V0.automerge-noci-and-running: when an auto-merge with settle:true
// lands while the thread is running or has background tasks, settleOnLand waits
// until the thread is idle before settling.
func TestAutoMergeWhileRunningSettleOnLandWaitsForIdle(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)
	const head = "abc1234def5678"
	url := "https://github.com/acme/app/pull/88"

	th := &Thread{ID: "t1", Title: "Fix", Cwd: "/w/app", CreatedAt: now, UpdatedAt: now}
	th.Running = true
	th.RunStartedAt = &now
	th, _, _, err := Reduce(th, &View{}, greenPR(url, head, now), now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{
			ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge,
			Settle: true, SettleAuto: true,
			Args: map[string]any{"pr": url, "head": head},
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	// Auto-merge fires while the thread is still running.
	asks := AutoMergeAsks(th)
	if len(asks) != 1 {
		t.Fatalf("AutoMergeAsks while running = %+v, want 1", asks)
	}
	th, _, res, err := Reduce(th, &View{}, autoIn("acme/app"), now)
	if err != nil {
		t.Fatal(err)
	}
	ef := res.Effects[0]
	if th.Changes[0].SettleOnLand == nil {
		t.Fatal("SettleOnLand dropped on auto-merge")
	}
	if vs := CheckThread(th, &View{}, now, acmeOn); len(vs) != 0 {
		t.Fatalf("invariants while merging during run: %+v", vs)
	}

	// Merge succeeds and PR lands while the thread is still running and has a task.
	th.Tasks = []Task{{ID: "k1", Status: TaskRunning, Background: true, Type: "local_bash"}}
	t1 := now.Add(time.Minute)
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: FromEffect("fx1"), Kind: KindEffectResult, Thread: "t1",
		Args: EffectResult{Effect: ef, OK: true, Text: "merged"},
	}, t1)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: url, Repo: "acme/app", Number: 88, State: PRMerged, Checks: ChecksPass, Head: head, CheckedAt: &t1},
	}, t1)
	if err != nil {
		t.Fatal(err)
	}
	if th.Settle.At != nil {
		t.Fatalf("settled while still running: %+v", th.Settle)
	}
	if th.SettleAsk == nil || !th.SettleAsk.Auto {
		t.Fatalf("SettleAsk = %+v, want auto delivery waiting for idle", th.SettleAsk)
	}
	if vs := CheckThread(th, &View{}, t1, acmeOn); len(vs) != 0 {
		t.Fatalf("invariants after land during run: %+v", vs)
	}

	// Run ends, but background task still runs: still must not settle.
	t2 := t1.Add(time.Minute)
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Thread: "t1", Args: RunEndedArgs{}}, t2)
	if err != nil {
		t.Fatal(err)
	}
	if th.Settle.At != nil {
		t.Fatalf("settled while background task still running: %+v", th.Settle)
	}

	// Background task ends: now idle, so settleDelivered settles the thread.
	t3 := t2.Add(time.Minute)
	th, _, _, err = Reduce(th, &View{}, Input{
		Source: Observer(ObsProcess), Kind: KindTask, Thread: "t1",
		Args: TaskArgs{Task: Task{ID: "k1", Status: TaskCompleted}},
	}, t3)
	if err != nil {
		t.Fatal(err)
	}
	if th.Settle.At == nil {
		t.Fatalf("did not settle once run and task ended: settleAsk=%+v", th.SettleAsk)
	}
	if vs := CheckThread(th, &View{}, t3, acmeOn); len(vs) != 0 {
		t.Fatalf("invariants after settle: %+v", vs)
	}
}

// an auto-merge at work sends no push; what the owner must act on,
// or asked to hear, still does.
func TestPushQuietFollowsTheAutoMerge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 18, 13, 0, 0, 0, time.UTC)
	const head = "abc1234def5678"
	url := "https://github.com/acme/app/pull/88"
	on := func(repo string) bool { return RepoKey(repo) == "acme/app" }
	off := func(string) bool { return false }
	th := askMerge(t, url, now)
	later := now.Add(time.Minute)
	th, _, _, err := Reduce(th, &View{}, greenPR(url, head, later), later)
	if err != nil {
		t.Fatal(err)
	}
	if !PushQuiet(th, Asking, on) {
		t.Fatal("an ask Fyr approves itself pushes")
	}
	if PushQuiet(th, Asking, off) {
		t.Fatal("an ask in a repo without the setting is quiet")
	}
	th.Running = true
	if !PushQuiet(th, Asking, on) {
		t.Fatal("an ask Fyr approves when the run ends pushes")
	}
	th.Running = false
	other := Decision{ID: "d_q", Kind: DecisionAsk, CreatedAt: later, Questions: []Question{{Question: "Which?"}}}
	th.Decisions = append(th.Decisions, other)
	if PushQuiet(th, Asking, on) {
		t.Fatal("a question beside the ask is quiet")
	}
	th.Decisions = th.Decisions[:1]

	if PushQuiet(th, Done, on) {
		t.Fatal("done is quiet before any auto-merge")
	}
	th, _, _, err = Reduce(th, &View{}, autoIn("acme/app"), later)
	if err != nil {
		t.Fatal(err)
	}
	// the running merge is Waiting, not a Ready PR in
	// Your move; it stays quiet.
	if got := Compute(th, &View{}, later).State; got != Waiting || !PushQuiet(th, got, on) {
		t.Fatalf("the PR of the running merge: %s, quiet %v", got, PushQuiet(th, got, on))
	}
	if !PushQuiet(th, Done, on) {
		t.Fatal("done after the auto-merge pushes")
	}
	if PushQuiet(th, Failed, on) {
		t.Fatal("a failure is quiet")
	}

	c := FindChange(th, th.QuietMerge)
	setCondition(c, CondMerge, CondFail, "Merge refused", ByObserved, later)
	if PushQuiet(th, Done, on) || PushQuiet(th, Blocked, on) {
		t.Fatal("a refused merge is quiet")
	}
	dropConditions(c, CondMerge)
	c.PR.Head = "fff0000fff0000"
	if PushQuiet(th, Done, on) {
		t.Fatal("a new head is quiet")
	}
	c.PR.Head = head
	c.Phase = PhaseLive
	if PushQuiet(th, Done, on) {
		t.Fatal("a live deploy is quiet")
	}
	c.Phase = PhaseLanded
	if !PushQuiet(th, Done, on) {
		t.Fatal("the landed merge pushes")
	}
	DecisionOpened(th, other)
	th.Decisions = nil
	if PushQuiet(th, Done, on) {
		t.Fatal("done after a new question is quiet")
	}
}

// selfMerging is a thread whose merge ask Fyr will merge when its run ends.
func selfMerging(t *testing.T, now time.Time) *Thread {
	t.Helper()
	th := askMerge(t, "https://github.com/acme/app/pull/88", now)
	th.Changes[0].PR.MergeState = "CLEAN"
	th.Running = true
	return th
}

func acmeOn(repo string) bool { return RepoKey(repo) == "acme/app" }

// a merge ask Fyr merges by itself once the turn ends is not
// an ask of the owner: the thread reads Working, its change a muted line.
func TestSelfMergingAskIsNotInNeedsYou(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	th := selfMerging(t, now)
	if a := ComputeWith(th, &View{}, now, acmeOn); a.State != Working || a.Section != WorkingSec {
		t.Fatalf("attention %+v, want working", a)
	}
	n := ChangeNeedWith(th, &th.Changes[0], acmeOn)
	if n == nil || n.Cause != CauseAutoMerge || !n.Muted || n.Text != SelfMergeText {
		t.Fatalf("need %+v", n)
	}
	if len(th.Decisions) != 1 {
		t.Fatal("the ask must stay open so the owner can still press Merge")
	}
	th.Running = false
	if a := ComputeWith(th, &View{SeenAt: now.Add(time.Hour)}, now, acmeOn); a.Section == NeedsYou {
		t.Fatalf("idle, about to merge: %+v", a)
	}
}

// the ask counts again when Fyr would no longer merge it.
func TestSelfMergingAskComesBack(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	off := func(string) bool { return false }
	for name, tc := range map[string]struct {
		on  func(string) bool
		mut func(*Thread)
	}{
		"repo off":   {off, func(*Thread) {}},
		"no setting": {nil, func(*Thread) {}},
		"head moved": {acmeOn, func(th *Thread) { th.Changes[0].PR.Head = "fff0000aaaa1111" }},
		"not ready":  {acmeOn, func(th *Thread) { th.Changes[0].PR.MergeState = "BLOCKED" }},
	} {
		th := selfMerging(t, now)
		tc.mut(th)
		if a := ComputeWith(th, &View{}, now, tc.on); a.State != Asking || a.Section != NeedsYou {
			t.Errorf("%s: attention %+v, want asking", name, a)
		}
		if n := ChangeNeedWith(th, &th.Changes[0], tc.on); n == nil || n.Cause != CauseAsk || n.Muted {
			t.Errorf("%s: need %+v", name, n)
		}
	}
}

// a question beside it keeps the thread asking, and a merge
// that happens by itself does not break a snooze.
func TestSelfMergingAskBesideAQuestionAndASnooze(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	th := selfMerging(t, now)
	th.Decisions = append(th.Decisions, Decision{ID: "d_q", Kind: DecisionAsk, CreatedAt: now})
	if a := ComputeWith(th, &View{}, now, acmeOn); a.State != Asking || a.Reason != string(DecisionAsk) {
		t.Fatalf("with a question: %+v", a)
	}
	th = selfMerging(t, now)
	th.Decisions[0].CreatedAt = now.Add(time.Minute)
	v := snoozed(View{}, now.Add(time.Hour), now)
	if a := ComputeWith(th, &v, now.Add(2*time.Minute), acmeOn); a.State != Snoozed {
		t.Fatalf("snooze: %+v", a)
	}
}
