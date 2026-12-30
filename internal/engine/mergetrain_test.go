package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/mergetrain"
)

// SPEC 8.4, four PRs of one repo wait for CI with open merge
// asks. Fyr runs them as one train; #4 conflicts and is left out, the train
// is red, bisecting finds #3, so #1 and #2 pass, #3 blocks its thread, and
// only #1 and #2 have their runner jobs cancelled, after their green
// local/test. Auto-merge then merges in train order: #2 waits for #1.
func TestMergeTrainBisectsAndKeepsOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/app"
	head := func(n int) string { return fmt.Sprintf("%040d", n) }
	url := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
	ids := map[int]string{}
	observe := func(n int, st core.PRState, checks core.Checks) {
		coretest.Patch(h.e, ids[n], func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{URL: url(n), Repo: repo, Number: n, State: st, Checks: checks, Head: head(n), MergeState: "CLEAN"}, now)
			return nil
		})
	}
	for n := 1; n <= 4; n++ {
		ids[n] = h.create(fmt.Sprintf("pr %d", n))
		h.wait(ids[n], "done", state(core.Done))
		observe(n, core.PROpen, core.ChecksPending)
		c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
		if out, isErr := callAs(t, h.e, ids[n], "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr {
			t.Fatalf("change_request #%d: %s", n, out)
		}
		time.Sleep(5 * time.Millisecond) // the asks are made in order
	}
	dir := t.TempDir()
	h.e.mu.Lock()
	h.e.projects["p_train"] = &core.Project{ID: "p_train", Name: "app", Folder: dir}
	h.e.mu.Unlock()
	h.e.trainRepos = map[string]string{dir: repo}

	var mu sync.Mutex
	var runs [][]int
	h.e.TrainGate = func(_ context.Context, d string, prs []int) mergetrain.Result {
		mu.Lock()
		runs = append(runs, slices.Clone(prs))
		mu.Unlock()
		if d != dir {
			t.Errorf("gate ran in %s", d)
		}
		r := mergetrain.Result{OK: !slices.Contains(prs, 3), Covers: []string{"checks.yml"}}
		if slices.Contains(prs, 4) {
			r.Left = []int{4}
		}
		return r
	}
	var gh []string
	call := func(c string) {
		mu.Lock()
		gh = append(gh, c)
		mu.Unlock()
	}
	h.e.Forge = &fakeForge{e: h.e, t: t,
		commitStatus: func(_ context.Context, repo, sha, name string) (string, error) {
			call(fmt.Sprintf("repos/%s/commits/%s/status %s", repo, sha, name))
			return "success", nil
		},
		activeRuns: func(_ context.Context, repo, sha string, workflows []string) ([]string, error) {
			if !slices.Equal(workflows, []string{"checks.yml"}) {
				t.Errorf("asked for the runs of %v", workflows)
			}
			call(fmt.Sprintf("repos/%s/actions/runs?head_sha=%s", repo, sha))
			return []string{"77"}, nil
		},
		coverRuns: func(repo string, ids []string) error {
			call(fmt.Sprintf("cover %s %v", repo, ids))
			return nil
		},
		cancelRun: func(_ context.Context, repo, id string) error {
			call(fmt.Sprintf("repos/%s/actions/runs/%s/cancel", repo, id))
			return nil
		}}

	// V0.update-waits-for-work: an update that comes goes first.
	coming := true
	h.e.UpdateComing = func() bool { return coming }
	guardDeps(t, h.e)
	h.e.TrainOnce(context.Background())
	if len(runs) != 0 {
		t.Fatalf("a train started before the update: %v", runs)
	}
	coming = false
	h.e.TrainOnce(context.Background())

	if want := [][]int{{1, 2, 3, 4}, {1, 2}}; !slices.EqualFunc(runs, want, slices.Equal) {
		t.Fatalf("gate runs %v, want %v", runs, want)
	}
	cond := func(n int) *core.Condition {
		c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
		for i := range c.Conditions {
			if c.Conditions[i].Type == core.CondTrain {
				return &c.Conditions[i]
			}
		}
		return nil
	}
	for n, want := range map[int]core.CondStatus{1: core.CondOK, 2: core.CondOK, 3: core.CondFail, 4: core.CondFail} {
		if k := cond(n); k == nil || k.Status != want {
			t.Fatalf("#%d train condition %+v, want %s", n, k, want)
		}
	}
	if k := cond(3); !strings.Contains(k.Reason, "breaks merge train train-1") || !strings.Contains(k.Reason, "#1 #2 #3") {
		t.Fatalf("#3 reason %q", k.Reason)
	}
	if k := cond(4); !strings.Contains(k.Reason, "rebase on main after train-1 lands") {
		t.Fatalf("#4 reason %q", k.Reason)
	}
	ts := h.e.TrainState()
	if len(ts) != 1 || ts[0].State != TrainBroke || ts[0].Culprit != 3 || !slices.Equal(ts[0].Passed, []int{1, 2}) || !slices.Equal(ts[0].Left, []int{4}) || ts[0].Runs != 2 {
		t.Fatalf("state %+v", ts)
	}
	// Cancelled only for #1 and #2, each after its status read, and recorded
	// before the cancel (V0.train-covered-runs).
	var cancels []string
	for i, c := range gh {
		if strings.Contains(c, "/cancel") {
			cancels = append(cancels, c)
			if i < 3 || !strings.Contains(gh[i-3], "/status") || gh[i-1] != "cover acme/app [77]" {
				t.Fatalf("cancel without a status read and a record before it: %v", gh)
			}
		}
	}
	if len(cancels) != 2 || !strings.Contains(cancels[0], "runs/77/cancel") {
		t.Fatalf("cancels %v (all: %v)", cancels, gh)
	}
	for _, c := range gh {
		if strings.Contains(c, head(3)) || strings.Contains(c, head(4)) {
			t.Fatalf("touched #3 or #4: %s", c)
		}
	}
	// A second pass forms no train: #1–#4 were all decided on these heads.
	h.e.TrainOnce(context.Background())
	if len(runs) != 2 {
		t.Fatalf("ran again: %v", runs)
	}

	// Train order: with auto-merge on, #2 is green first but waits for #1.
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}
	observe(2, core.PROpen, core.ChecksPass)
	time.Sleep(100 * time.Millisecond)
	if h.r.n() != 0 {
		t.Fatalf("#2 merged before #1: %d", h.r.n())
	}
	observe(1, core.PROpen, core.ChecksPass)
	eventually(t, "#1 merged", func() bool { return h.r.n() == 1 })
	observe(1, core.PRMerged, core.ChecksPass)
	h.e.nudgeTrainOrder()
	eventually(t, "#2 merged after #1", func() bool { return h.r.n() == 2 })

	// the ended train stays on the fronts while a member is
	// open on its tested head, and goes once all have merged or closed; the
	// merged culprit's "breaks merge train" goes with its PR.
	observe(2, core.PRMerged, core.ChecksPass)
	if ts := h.e.TrainState(); len(ts) != 1 {
		t.Fatalf("with #3 and #4 open: %+v", ts)
	}
	observe(3, core.PRMerged, core.ChecksPass)
	observe(4, core.PRClosed, core.ChecksPending)
	if ts := h.e.TrainState(); len(ts) != 0 {
		t.Fatalf("every member merged or closed, still shown: %+v", ts)
	}
	if k := cond(3); k != nil {
		t.Fatalf("#3 merged, train condition stays: %+v", k)
	}
}

// auto-merge needs a green that saw current main. A stale green
// (its pull_request run was created before main's tip) does not merge; it
// joins a train of its own, and merges on that train's green, which names
// main. A fresh green merges at once. In a passed train, main moving by an
// earlier member's merge keeps the next member fresh; any other move of
// main makes it stale.
func TestAutoMergeNeedsFreshCI(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/app"
	sha := func(s string, n int) string { return fmt.Sprintf("%s%02d%036d", s, n, 0) }
	head := func(n int) string { return sha("aa", n) }
	url := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }
	ids := map[int]string{}
	observe := func(n int, f func(p *core.PR)) {
		p := core.PR{URL: url(n), Repo: repo, Number: n, State: core.PROpen, Checks: core.ChecksPass, Head: head(n), MergeState: "CLEAN", Base: "main"}
		f(&p)
		coretest.Patch(h.e, ids[n], func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, p, now)
			return nil
		})
	}
	merged := func() int { return h.r.n() }
	mainM := func(n int) string { return sha("cc", n) }
	open := func(n int) {
		ids[n] = h.create(fmt.Sprintf("pr %d", n))
		h.wait(ids[n], "done", state(core.Done))
		observe(n, func(p *core.PR) { p.Checks = core.ChecksPending })
		c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
		if out, isErr := callAs(t, h.e, ids[n], "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr {
			t.Fatalf("change_request #%d: %s", n, out)
		}
		time.Sleep(5 * time.Millisecond)
	}
	open(5)
	open(6)
	dir := t.TempDir()
	h.e.mu.Lock()
	h.e.projects["p_train"] = &core.Project{ID: "p_train", Name: "app", Folder: dir}
	h.e.mu.Unlock()
	h.e.trainRepos = map[string]string{dir: repo}
	var mu sync.Mutex
	var runs [][]int
	gateMain := mainM(0)
	h.e.TrainGate = func(_ context.Context, _ string, prs []int) mergetrain.Result {
		mu.Lock()
		defer mu.Unlock()
		runs = append(runs, slices.Clone(prs))
		return mergetrain.Result{OK: true, Main: gateMain}
	}
	h.e.Forge = &fakeForge{e: h.e, t: t,
		commitStatus: func(context.Context, string, string, string) (string, error) { return "", nil }}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}

	// A fresh green (#6: its run was created after main's tip) merges.
	observe(6, func(p *core.PR) { p.Main, p.MainAt, p.CIAt = mainM(0), at(0), at(1) })
	eventually(t, "#6 merged", func() bool { return merged() == 1 })

	// A stale green (#5: its run predates main's tip) is refused, and the
	// card says why.
	observe(5, func(p *core.PR) { p.Main, p.MainAt, p.CIAt = mainM(0), at(2), at(1) })
	time.Sleep(100 * time.Millisecond)
	if merged() != 1 {
		t.Fatalf("a stale green merged")
	}
	if c := changeOf(h, ids[5], fmt.Sprintf("pr:%s#5", repo)); core.CIStale(c) != core.CIStaleWhy {
		t.Fatalf("#5 stale = %q", core.CIStale(c))
	}
	// It joins a train alone (no pile-up needed), and merges on the
	// train's local/test, which names main.
	h.e.TrainOnce(context.Background())
	if len(runs) != 1 || !slices.Equal(runs[0], []int{5}) {
		t.Fatalf("runs %v", runs)
	}
	observe(5, func(p *core.PR) { p.Main, p.MainAt, p.CIAt, p.CIBase = mainM(0), at(2), at(1), mainM(0)[:12] })
	eventually(t, "#5 merged on the train's green", func() bool { return merged() == 2 })

	// A train of #1 #2 #3 passes on main M0.
	for _, n := range []int{1, 2, 3} {
		open(n)
	}
	h.e.TrainOnce(context.Background())
	if len(runs) != 2 || !slices.Equal(runs[1], []int{1, 2, 3}) {
		t.Fatalf("runs %v", runs)
	}
	observe(1, func(p *core.PR) { p.Main, p.MainAt, p.CIBase = mainM(0), at(2), mainM(0)[:12] })
	eventually(t, "#1 merged", func() bool { return merged() == 3 })
	// #1 lands: main is M1, whose parent is M0. #2 is still fresh.
	observe(1, func(p *core.PR) { p.State, p.MergeSHA, p.MergeParent = core.PRMerged, mainM(1), mainM(0) })
	observe(2, func(p *core.PR) { p.Main, p.MainAt, p.CIBase = mainM(1), at(3), mainM(0)[:12] })
	h.e.nudgeTrainOrder()
	eventually(t, "#2 merged after #1", func() bool { return merged() == 4 })
	// #2 lands (M2 on M1), then an unrelated commit X lands on top: #3 is
	// stale, and stays unmerged.
	observe(2, func(p *core.PR) { p.State, p.MergeSHA, p.MergeParent = core.PRMerged, mainM(2), mainM(1) })
	observe(3, func(p *core.PR) { p.Main, p.MainAt, p.CIBase = mainM(9), at(5), mainM(0)[:12] })
	h.e.nudgeTrainOrder()
	time.Sleep(100 * time.Millisecond)
	if merged() != 4 {
		t.Fatalf("#3 merged on a main a stranger moved")
	}
	if c := changeOf(h, ids[3], fmt.Sprintf("pr:%s#3", repo)); core.CIStale(c) == "" {
		t.Fatalf("#3 reads fresh")
	}
}

// a gate that fails on every train, even the one-PR
// prefix, is tested on main alone before any PR is blamed. When main fails
// too, no PR breaks the train: none is marked seen or told it fails, and the
// train ends in error, and the repo forms no train for TrainMainRedHold.
// When main passes, the first PR is the culprit.
func TestMergeTrainGateRedOnMainBlamesNoPR(t *testing.T) {
	for _, mainOK := range []bool{false, true} {
		t.Run(fmt.Sprintf("mainOK=%v", mainOK), func(t *testing.T) {
			h := newHarness(t, time.Minute)
			const repo = "acme/app"
			head := func(n int) string { return fmt.Sprintf("%040d", n) }
			url := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
			ids := map[int]string{}
			for n := 1; n <= 3; n++ {
				ids[n] = h.create(fmt.Sprintf("pr %d", n))
				h.wait(ids[n], "done", state(core.Done))
				coretest.Patch(h.e, ids[n], func(t *core.Thread, now time.Time) []core.Event {
					core.PRObserved(t, core.PR{URL: url(n), Repo: repo, Number: n, State: core.PROpen, Checks: core.ChecksPending, Head: head(n), MergeState: "CLEAN"}, now)
					return nil
				})
				c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
				if out, isErr := callAs(t, h.e, ids[n], "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr {
					t.Fatalf("change_request #%d: %s", n, out)
				}
				time.Sleep(5 * time.Millisecond)
			}
			dir := t.TempDir()
			h.e.mu.Lock()
			h.e.projects["p_train"] = &core.Project{ID: "p_train", Name: "app", Folder: dir}
			h.e.mu.Unlock()
			h.e.trainRepos = map[string]string{dir: repo}

			var runs [][]int
			h.e.TrainGate = func(_ context.Context, _ string, prs []int) mergetrain.Result {
				runs = append(runs, slices.Clone(prs))
				if len(prs) == 0 {
					return mergetrain.Result{OK: mainOK, Tail: "line 35: awk: command not found"}
				}
				return mergetrain.Result{Tail: "line 35: awk: command not found"}
			}
			h.e.TrainOnce(context.Background())

			if want := [][]int{{1, 2, 3}, {1, 2}, {1}, {}}; !slices.EqualFunc(runs, want, slices.Equal) {
				t.Fatalf("gate runs %v, want %v", runs, want)
			}
			cond := func(n int) *core.Condition {
				c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
				for i := range c.Conditions {
					if c.Conditions[i].Type == core.CondTrain {
						return &c.Conditions[i]
					}
				}
				return nil
			}
			ts := h.e.TrainState()
			if len(ts) != 1 {
				t.Fatalf("state %+v", ts)
			}
			if mainOK {
				if k := cond(1); k == nil || k.Status != core.CondFail || !strings.Contains(k.Reason, "breaks merge train") {
					t.Fatalf("#1 condition %+v", k)
				}
				if ts[0].State != TrainBroke || ts[0].Culprit != 1 {
					t.Fatalf("state %+v", ts[0])
				}
				return
			}
			for n := 1; n <= 3; n++ {
				if k := cond(n); k != nil && k.Status == core.CondFail {
					t.Fatalf("#%d blamed: %+v", n, k)
				}
			}
			if len(h.e.trainSeen) != 0 {
				t.Fatalf("marked seen: %v", h.e.trainSeen)
			}
			if ts[0].State != TrainError || ts[0].Culprit != 0 || !strings.Contains(ts[0].Note, "fails on main") || !strings.Contains(ts[0].Note, "awk: command not found") {
				t.Fatalf("state %+v", ts[0])
			}
			// The repo is held: the next pass does not run the same red train again.
			h.e.TrainOnce(context.Background())
			if len(runs) != 4 {
				t.Fatalf("ran again while held: %v", runs)
			}
		})
	}
}

// V0.train-covered-runs: Fyr cancels nothing when the gate names no workflow
// it covers, when the head has no green local/test, or when the runs could
// not be recorded: a cancel without a record would read as a failed check.
func TestTrainCancelsOnlyWhatItRecorded(t *testing.T) {
	t.Parallel()
	mem := mergetrain.Member{PR: "https://github.com/acme/app/pull/1", Number: 1, Head: "h1"}
	for name, c := range map[string]struct {
		covers []string
		status string
		record error
		want   int
	}{
		"covered":           {[]string{"checks.yml"}, "success", nil, 1},
		"nothing named":     {nil, "success", nil, 0},
		"no green status":   {[]string{"checks.yml"}, "failure", nil, 0},
		"the record failed": {[]string{"checks.yml"}, "success", errNotSet, 0},
	} {
		cancels := 0
		e := &Engine{}
		e.Forge = &fakeForge{
			commitStatus: func(context.Context, string, string, string) (string, error) { return c.status, nil },
			activeRuns:   func(context.Context, string, string, []string) ([]string, error) { return []string{"77"}, nil },
			coverRuns:    func(string, []string) error { return c.record },
			cancelRun:    func(context.Context, string, string) error { cancels++; return nil },
		}
		newMergeTrain(e).cancelRedundantRuns(context.Background(), "acme/app", mem, c.covers)
		if cancels != c.want {
			t.Errorf("%s: %d cancels, want %d", name, cancels, c.want)
		}
	}
}
