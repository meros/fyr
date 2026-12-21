package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var ct0 = time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)

// SPEC 0.5 V0.59 (1), (5): change_open is idempotent by key; a second call
// fills only what is empty.
func TestOpenChangeIdempotent(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	c, made, err := OpenChange(th, ChangeOpen{Key: "k8s:prod/api", Kind: "infra", Title: "Raise api replicas", Targets: []string{"k8s:prod/api"}}, ByAgent, ct0)
	if err != nil || !made || c.Phase != PhaseWorking || c.ID != ChangeID("k8s:prod/api") {
		t.Fatalf("open: %+v %v %v", c, made, err)
	}
	c2, made2, _ := OpenChange(th, ChangeOpen{Key: "k8s:prod/api", Title: "Other", Targets: []string{"k8s:staging/api"}}, ByAgent, ct0)
	if made2 || len(th.Changes) != 1 || c2.Title != "Raise api replicas" || len(c2.Targets) != 2 {
		t.Fatalf("second open: %+v", th.Changes)
	}
	if _, _, err := OpenChange(th, ChangeOpen{Key: ""}, ByAgent, ct0); err == nil {
		t.Fatal("an empty key was accepted")
	}
	if _, _, err := OpenChange(th, ChangeOpen{Key: "x", Kind: "spaceship"}, ByAgent, ct0); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
	if FindChange(th, "k8s:prod/api") != FindChange(th, c.ID) {
		t.Fatal("find by key and by id differ")
	}
}

// SPEC 0.5 V0.59 (2): facts beat claims; the agent never approves.
func TestFactsBeatClaims(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	ChangePRObserved(th, PR{URL: "https://github.com/o/r/pull/7", Repo: "o/r", Number: 7, Title: "Fix it", State: "OPEN", Checks: "fail"}, ct0)
	c := &th.Changes[0]
	if c.Phase != PhaseReview || c.PhaseBy != ByObserved || c.Kind != "code" {
		t.Fatalf("observed PR: %+v", c)
	}
	if err := UpdateChange(th, c, ChangeUpdate{Phase: PhaseLanded}, ByAgent, ct0); err == nil || !strings.Contains(err.Error(), "observes") {
		t.Fatalf("agent moved an observed phase: %v", err)
	}
	if err := UpdateChange(th, c, ChangeUpdate{Conditions: []Condition{{Type: "checks", Status: "ok"}}}, ByAgent, ct0); err == nil {
		t.Fatal("agent overwrote an observed condition")
	}
	other, _, _ := OpenChange(th, ChangeOpen{Key: "doc:spec", Kind: "doc", Title: "Spec"}, ByAgent, ct0)
	for _, typ := range []CondType{"review", "approval"} {
		if err := UpdateChange(th, other, ChangeUpdate{Conditions: []Condition{{Type: typ, Status: "ok"}}}, ByAgent, ct0); err == nil {
			t.Fatalf("agent marked %s ok", typ)
		}
	}
	if err := UpdateChange(th, other, ChangeUpdate{Phase: PhaseReview, Conditions: []Condition{{Type: "lint", Status: "ok"}}}, ByAgent, ct0); err != nil {
		t.Fatalf("a plain report failed: %v", err)
	}
	if other.Phase != PhaseReview || other.PhaseBy != ByAgent {
		t.Fatalf("reported phase: %+v", other)
	}
	if err := UpdateChange(th, c, ChangeUpdate{Phase: PhaseLive}, ByOwner, ct0); err != nil {
		t.Fatalf("the owner may set any phase: %v", err)
	}
}

// SPEC 0.5 V0.59 (4): every PR is a code change, found by URL, else by its
// head branch; merged is landed, closed abandoned. #35: a PR on a branch
// whose host record the thread shows follows that record.
func TestPRBecomesCodeChange(t *testing.T) {
	t.Parallel()
	th := &Thread{Refs: []Ref{{ID: "c_rec", Repo: "github.com/o/r", Branch: "feat"}}}
	ChangePRObserved(th, PR{URL: "https://github.com/o/r/pull/9", Repo: "o/r", Number: 9, Title: "Feature", State: "OPEN", Checks: "pending", Branch: "feat"}, ct0)
	if len(th.Changes) != 1 {
		t.Fatalf("changes: %+v", th.Changes)
	}
	c := &th.Changes[0]
	if c.Title != "Feature" || c.Phase != PhaseReview || c.PRURL() == "" || c.Observed != "c_rec" {
		t.Fatalf("PR change: %+v", c)
	}
	// A second PR of the same thread is its own change.
	ChangePRObserved(th, PR{URL: "https://github.com/o/other/pull/3", Repo: "o/other", Number: 3, State: "OPEN"}, ct0)
	if len(th.Changes) != 2 || len(PRURLs(th, ct0)) != 2 {
		t.Fatalf("second PR: %+v", th.Changes)
	}
	ChangePRObserved(th, PR{URL: "https://github.com/o/r/pull/9", Repo: "o/r", Number: 9, State: "MERGED", Branch: "feat"}, ct0.Add(time.Hour))
	ChangePRObserved(th, PR{URL: "https://github.com/o/other/pull/3", Repo: "o/other", Number: 3, State: "CLOSED"}, ct0.Add(time.Hour))
	if th.Changes[0].Phase != PhaseLanded || th.Changes[1].Phase != PhaseAbandoned || len(PRURLs(th, ct0)) != 0 {
		t.Fatalf("after merge and close: %s %s", th.Changes[0].Phase, th.Changes[1].Phase)
	}
	// PRObserved makes the change and the main change.
	th2 := &Thread{}
	PRObserved(th2, PR{URL: "https://github.com/o/r/pull/1", Repo: "o/r", Number: 1, State: "OPEN"}, ct0)
	if th2.MainPR() == nil || len(th2.Changes) != 1 {
		t.Fatalf("PRObserved: %+v %+v", th2.MainPR(), th2.Changes)
	}
}

// observe lands git facts on the host records rs, as the engine does.
func observe(t *testing.T, rs []*Change, g GitFacts, now time.Time) ([]*Change, *Change) {
	t.Helper()
	before, after, _, err := ReduceRecord(rs, Input{Source: Observer(ObsGit), Kind: KindGitObserved, Args: g}, now)
	if err != nil {
		t.Fatal(err)
	}
	if after == nil {
		return rs, nil
	}
	if before == nil {
		return append(rs, after), after
	}
	out := slices.Clone(rs)
	out[slices.Index(rs, before)] = after
	return out, after
}

// SPEC 0.5 V0.59 (3), #35: a branch with work has a host record; clean and
// pushed follow the facts; a branch with nothing ahead makes none (V0.95 (4)).
func TestGitObserved(t *testing.T) {
	t.Parallel()
	rs, c := observe(t, nil, GitFacts{Branch: "feat", Base: "origin/main", Dirty: 3}, ct0)
	if c != nil {
		t.Fatal("a branch with nothing ahead made a record")
	}
	rs, c = observe(t, rs, GitFacts{Repo: "github.com/o/r", Path: "/w/r", Branch: "feat", Base: "origin/main", Ahead: 1, Dirty: 3, Head: "h0"}, ct0)
	if c == nil || c.Phase != PhaseWorking || condition(c, "clean").Status != "pending" || condition(c, "pushed").Status != "ok" {
		t.Fatalf("dirty feat: %+v", c)
	}
	if !strings.Contains(condition(c, "clean").Reason, "3 files") {
		t.Fatalf("reason: %q", condition(c, "clean").Reason)
	}
	if w := c.Workspace; w == nil || w.Repo != "github.com/o/r" || w.Path != "/w/r" || w.Branch != "feat" || w.Base != "origin/main" {
		t.Fatalf("workspace: %+v", c.Workspace)
	}
	rs, c = observe(t, rs, GitFacts{Repo: "github.com/o/r", Path: "/w/r", Branch: "feat", Base: "origin/main", Ahead: 1, Unpushed: 1, Head: "h1"}, ct0)
	if len(rs) != 1 || condition(c, "clean").Status != "ok" || condition(c, "pushed").Status != "pending" || len(c.Revisions) != 2 {
		t.Fatalf("after commit: %d records, %+v", len(rs), c)
	}
	// Pending never blocks.
	if r := c.Blocking(); r != "" {
		t.Fatalf("pending blocked: %q", r)
	}
	// The same branch name in another repo is another record.
	if rs, _ = observe(t, rs, GitFacts{Repo: "github.com/o/other", Branch: "feat", Ahead: 1, Dirty: 1}, ct0); len(rs) != 2 {
		t.Fatalf("records: %d", len(rs))
	}
}

// SPEC 0.5 V0.59 (5): a new revision resets observed and reported
// conditions; the same revision twice is one.
func TestReviseResetsConditions(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	c, _, _ := OpenChange(th, ChangeOpen{Key: "tf:prod", Kind: "infra", Title: "Plan"}, ByAgent, ct0)
	UpdateChange(th, c, ChangeUpdate{Conditions: []Condition{{Type: "plan", Status: "fail", Reason: "drift"}}}, ByAgent, ct0)
	if !ReviseChange(c, Revision{ID: "sha256:aa", Summary: "replan"}, ct0) {
		t.Fatal("revision not added")
	}
	if ReviseChange(c, Revision{ID: "sha256:aa"}, ct0) {
		t.Fatal("the same revision twice was added")
	}
	if k := condition(c, "plan"); k.Status != "pending" || len(c.Revisions) != 1 {
		t.Fatalf("after revise: %+v", c)
	}
}

// SPEC 0.5 V0.59 (6), V0.101: a failed condition of a stopped thread is
// Needs you; an ended change is not.
func TestChangeAttention(t *testing.T) {
	t.Parallel()
	th := &Thread{ActivityAt: ct0, Conversation: Conversation{Stopped: true}}
	c, _, _ := OpenChange(th, ChangeOpen{Key: "k8s:prod/api", Kind: "infra", Title: "api replicas"}, ByAgent, ct0)
	v := &View{SeenAt: ct0.Add(time.Minute)}
	if a := Compute(th, v, ct0.Add(2*time.Minute)); a.State != Seen {
		t.Fatalf("a working change alone: %+v", a)
	}
	UpdateChange(th, c, ChangeUpdate{Conditions: []Condition{{Type: "apply", Status: "fail", Reason: "apply failed on gke-prod"}}}, ByAgent, ct0)
	if a := Compute(th, v, ct0.Add(2*time.Minute)); a.State != Blocked || a.Reason != "api replicas: apply failed on gke-prod" {
		t.Fatalf("failed condition: %+v", a)
	}
	UpdateChange(th, c, ChangeUpdate{Phase: PhaseAbandoned}, ByAgent, ct0)
	if _, n := ThreadNeed(th); n != nil {
		t.Fatalf("an ended change needs the owner: %+v", n)
	}
}

// SPEC 0.5 V0.59 (7): settle when a change reaches a phase; live counts as
// landed.
func TestSettleWhenChange(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	c, _, _ := OpenChange(th, ChangeOpen{Key: "nix:server", Kind: "host", Title: "Rebuild"}, ByAgent, ct0)
	SettleWhenReached(th, c.ID, PhaseLanded, ByAgent, ct0)
	rules(th, ct0)
	UpdateChange(th, c, ChangeUpdate{Phase: PhaseReview}, ByAgent, ct0)
	rules(th, ct0)
	if th.Settle.At != nil {
		t.Fatal("settled before landed")
	}
	UpdateChange(th, c, ChangeUpdate{Phase: PhaseLive}, ByAgent, ct0)
	rules(th, ct0)
	if th.Settle.At == nil || Settling(th) {
		t.Fatal("live did not count as landed")
	}
}

// SPEC 0.5 V0.59 (1): at most 50 changes; ended ones go first.
func TestTrimChanges(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	for i := 0; i < 50; i++ {
		c, _, _ := OpenChange(th, ChangeOpen{Key: "k" + string(rune('A'+i))}, ByAgent, ct0)
		if i == 3 {
			c.Phase = PhaseAbandoned
		}
	}
	OpenChange(th, ChangeOpen{Key: "new"}, ByAgent, ct0.Add(time.Hour))
	if len(th.Changes) != 50 || FindChange(th, "k"+string(rune('A'+3))) != nil || FindChange(th, "new") == nil {
		t.Fatalf("trim: %d changes", len(th.Changes))
	}
}

// SPEC 0.5 V0.59 (6), decision 0018: a merged PR whose checks failed does not
// block the thread; the PR's checks, review and conflict describe it before
// the merge.
func TestMergedPRWithFailedChecksDoesNotBlock(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	pr := PR{URL: "https://github.com/o/r/pull/9", Repo: "o/r", Number: 9, Title: "Fix", State: "OPEN", Checks: "fail", Review: "CHANGES_REQUESTED", Conflict: true}
	ChangePRObserved(th, pr, ct0)
	if needText(th) == "" {
		t.Fatal("an open PR with failed checks did not block")
	}
	pr.State = "MERGED"
	ChangePRObserved(th, pr, ct0)
	if r := needText(th); r != "" {
		t.Fatalf("a merged PR blocked: %q", r)
	}
}

// SPEC 0.5 V0.59 (3), #35: new work on a branch after its record landed is
// a new record; the landed one keeps its history.
func TestGitObservedAfterLanded(t *testing.T) {
	t.Parallel()
	g := GitFacts{Repo: "github.com/o/r", Branch: "feat", Base: "origin/main", Ahead: 1, Head: "h1"}
	rs, old := observe(t, nil, g, ct0)
	_, landed, _, err := ReduceRecord(rs, Input{Source: Observer(ObsGit), Kind: KindGitEnded, Args: GitEnd{Change: old.ID, Merged: true}}, ct0)
	if err != nil || landed.Phase != PhaseLanded || landed.PhaseBy != ByObserved || landed.LandedAt == nil {
		t.Fatalf("not landed: %+v %v", landed, err)
	}
	if condition(landed, CondPushed) != nil {
		t.Fatalf("a landed branch keeps pushed: %+v", landed.Conditions)
	}
	rs = []*Change{landed}
	g.Head, g.Ahead, g.Unpushed = "h2", 1, 1
	rs, fresh := observe(t, rs, g, ct0)
	if len(rs) != 2 || fresh.ID == landed.ID || fresh.Key != ObservedKey(g.Repo, g.Branch)+"~2" || fresh.Phase != PhaseWorking {
		t.Fatalf("new work went onto the landed record: %+v", fresh)
	}
	if len(landed.Revisions) != 1 {
		t.Fatalf("landed record changed: %+v", landed)
	}
	if rs, _ = observe(t, rs, g, ct0); len(rs) != 2 {
		t.Fatal("a second observation made a third record")
	}
}

// SPEC 0.5 V0.59 (7): Unsettle cancels a settle_when on a change, and
// Settle replaces it.
func TestUnsettleCancelsSettleWhenChange(t *testing.T) {
	t.Parallel()
	th, v := &Thread{}, &View{}
	c, _, _ := OpenChange(th, ChangeOpen{Key: "nix:server", Kind: "host", Title: "Rebuild"}, ByAgent, ct0)
	SettleWhenReached(th, c.ID, PhaseLanded, ByAgent, ct0)
	un := OwnerCommands["thread.unsettle"]
	if r := un.Available(th, v, ct0); r != "" {
		t.Fatalf("unsettle not available: %q", r)
	}
	un.Apply(th, v, nil, ct0)
	if Settling(th) {
		t.Fatal("unsettle left settle_when armed")
	}
}

// SPEC 0.5 V0.60 (1): the thread's actions and its view's actions have their
// own runs; a running thread action does not block the view action with the
// same id, and the view's runs go with the view.
func TestThreadAndViewRunsApart(t *testing.T) {
	t.Parallel()
	th := &Thread{Live: &LiveView{Enabled: true}}
	thr, _ := HolderOf(th, OnThread)
	view, _ := HolderOf(th, OnView)
	a := ActionSpec{ID: "test", Label: "Test", Run: RunScript, Argv: []string{"true"}}
	if err := thr.Declare(a); err != nil {
		t.Fatal(err)
	}
	if err := view.Declare(a); err != nil {
		t.Fatal(err)
	}
	ta, va := *thr.Find("test"), *view.Find("test")
	thr.Started(ta, ct0)
	if r := view.Available(va); r != "" {
		t.Fatalf("the view's action is blocked by the thread's run: %q", r)
	}
	view.Started(va, ct0)
	view.Ended(va, true, 0, "", ct0)
	if r := thr.Available(ta); r != "It is running" {
		t.Fatalf("the view's end closed the thread's run: %q", r)
	}
	SetView(th, false)
	if len(th.Runs) != 1 || th.Runs[0].On != OnThread || len(th.Live.Runs) != 0 {
		t.Fatalf("view runs left after the view went off: %+v %+v", th.Runs, th.Live.Runs)
	}
}

// #32: a PR lives on its code change; the thread keeps the id of its main
// change. Two PRs are two changes with their own PR, and the main one is
// the PR the PR tab shows; linking another PR makes it the main one.
func TestPRLivesOnItsChange(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	PRObserved(th, PR{URL: "https://github.com/o/r/pull/1", State: "OPEN", Checks: "pending"}, ct0)
	ChangePRObserved(th, PR{URL: "https://github.com/o/r/pull/2", State: "OPEN", Checks: "pass"}, ct0)
	if len(th.Changes) != 2 || th.Changes[0].PR == nil || th.Changes[1].PR == nil {
		t.Fatalf("two PRs, two changes with a PR: %+v", th.Changes)
	}
	if p := th.MainPR(); p == nil || p.Number != 1 || th.MainChange != th.Changes[0].ID {
		t.Fatalf("main PR %+v (main change %q)", p, th.MainChange)
	}
	// Polling the main PR updates its change, and so the main PR.
	ChangePRObserved(th, PR{URL: "https://github.com/o/r/pull/1", Repo: "o/r", Number: 1, State: "OPEN", Checks: "fail", CheckedAt: &ct0}, ct0)
	if p := th.MainPR(); p.Checks != ChecksFail {
		t.Fatalf("polled main PR %+v", p)
	}
	// A link never overwrites what GitHub reported.
	PRObserved(th, PR{URL: "https://github.com/o/r/pull/1", State: "OPEN", Checks: "pending"}, ct0)
	if p := th.MainPR(); p.Checks != ChecksFail {
		t.Fatalf("a link reset the polled PR: %+v", p)
	}
	PRObserved(th, PR{URL: "https://github.com/o/r/pull/2", State: "OPEN"}, ct0)
	if p := th.MainPR(); p == nil || p.Number != 2 {
		t.Fatalf("linking the second PR: %+v", p)
	}
	// Evidence the agent attaches gives a change its PR, which the poller reads.
	c, _, _ := OpenChange(th, ChangeOpen{Key: "api", Kind: KindCode, Title: "API"}, ByAgent, ct0)
	AttachEvidence(c, []Evidence{{Kind: "pr", URL: "https://github.com/o/api/pull/4"}}, ct0)
	if c.PR == nil || c.PR.Repo != "o/api" || c.PR.Number != 4 || !slices.Contains(PRURLs(th, ct0), "https://github.com/o/api/pull/4") {
		t.Fatalf("attached PR: %+v", c.PR)
	}
}

// #32: attention has one source for blocked: the change's conditions. A
// failing PR blocks with its change's reason, the main PR or another one.
func TestPRBlocksThroughItsChange(t *testing.T) {
	t.Parallel()
	th := &Thread{Conversation: Conversation{Stopped: true}} // V0.101: idle 5 minutes
	PRObserved(th, PR{URL: "https://github.com/o/r/pull/1", Title: "Main", State: "OPEN", Checks: "fail"}, ct0)
	if a := Compute(th, &View{SeenAt: ct0.Add(time.Hour)}, ct0); a.State != Blocked || a.Reason != needText(th) || a.Reason != "Main: CI failed" {
		t.Fatalf("main PR: %+v", a)
	}
	th2 := &Thread{Conversation: Conversation{Stopped: true}}
	PRObserved(th2, PR{URL: "https://github.com/o/r/pull/1", Title: "Main", State: "OPEN", Checks: "pass"}, ct0)
	ChangePRObserved(th2, PR{URL: "https://github.com/o/r/pull/2", Title: "Other", State: "OPEN", Checks: "pass"}, ct0)
	ChangePRObserved(th2, PR{URL: "https://github.com/o/r/pull/2", Title: "Other", State: "OPEN", Checks: "pass"}, ct0.Add(time.Minute))
	if th2.ActivityAt != ct0 {
		t.Fatalf("polling alone moved activity: %v", th2.ActivityAt)
	}
	ChangePRObserved(th2, PR{URL: "https://github.com/o/r/pull/2", Title: "Other", State: "OPEN", Conflict: true}, ct0.Add(2*time.Minute))
	if a := Compute(th2, &View{SeenAt: ct0.Add(time.Hour)}, ct0); a.State != Blocked || a.Reason != "Other: Merge conflict" {
		t.Fatalf("second PR: %+v", a)
	}
	if th2.ActivityAt != ct0.Add(2*time.Minute) {
		t.Fatalf("a PR that starts to block moves activity: %v", th2.ActivityAt)
	}
}

// #32: "settle when merged" is a settle condition on the main change
// reaching landed; a closed PR does not settle.
func TestSettleWhenMergedIsTheMainChangeLanding(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	PRObserved(th, PR{URL: "https://github.com/o/r/pull/1", State: "OPEN", Checks: "pass"}, ct0)
	if r := OwnerCommands["thread.settleWhenMerged"].Available(th, &View{}, ct0); r != "" {
		t.Fatal(r)
	}
	OwnerCommands["thread.settleWhenMerged"].Apply(th, &View{}, nil, ct0)
	if w := SettleWhenChange(th); w == nil || w.Change != th.MainChange || w.Phase != PhaseLanded {
		t.Fatalf("settle when %+v", w)
	}
	if r := OwnerCommands["thread.settleWhenMerged"].Available(th, &View{}, ct0); r != "Already set" {
		t.Fatalf("armed twice: %q", r)
	}
	closed := *th
	closed.Changes, closed.Rules = slices.Clone(th.Changes), slices.Clone(th.Rules)
	ChangePRObserved(&closed, PR{URL: "https://github.com/o/r/pull/1", State: "CLOSED"}, ct0)
	rules(&closed, ct0)
	if closed.Settle.At != nil {
		t.Fatal("a closed PR settled the thread")
	}
	ChangePRObserved(th, PR{URL: "https://github.com/o/r/pull/1", State: "MERGED"}, ct0)
	rules(th, ct0)
	if th.Settle.At == nil || Settling(th) {
		t.Fatalf("merge did not settle: %+v", th.Settle)
	}
}
