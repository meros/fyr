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

// SPEC 8.4, V0.merge-train: four PRs of one repo wait for CI with open merge
// asks. Fyr runs them as one train; #4 conflicts and is left out, the train
// is red, bisecting finds #3, so #1 and #2 pass, #3 blocks its thread, and
// only #1 and #2 have their runner jobs cancelled, after their green
// local/test. Auto-merge then merges in train order: #2 waits for #1.
func TestMergeTrainBisectsAndKeepsOrder(t *testing.T) {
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
		if out, isErr := callAs(t, h.e, ids[n], "change_request", map[string]any{"change": c.ID, "ask": "merge"}); isErr {
			t.Fatalf("change_request #%d: %s", n, out)
		}
		time.Sleep(5 * time.Millisecond) // the asks are made in order
	}
	dir := t.TempDir()
	h.e.mu.Lock()
	h.e.projects["p_train"] = &core.Project{ID: "p_train", Name: "app", Folder: dir}
	h.e.mu.Unlock()
	h.e.train.repos = map[string]string{dir: repo}

	var mu sync.Mutex
	var runs [][]int
	h.e.TrainGate = func(_ context.Context, d string, prs []int) mergetrain.Result {
		mu.Lock()
		runs = append(runs, slices.Clone(prs))
		mu.Unlock()
		if d != dir {
			t.Errorf("gate ran in %s", d)
		}
		r := mergetrain.Result{OK: !slices.Contains(prs, 3)}
		if slices.Contains(prs, 4) {
			r.Left = []int{4}
		}
		return r
	}
	var gh []string
	h.e.TrainGh = func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		gh = append(gh, strings.Join(args, " "))
		mu.Unlock()
		switch {
		case strings.Contains(args[1], "/status"):
			return []byte("success\n"), nil
		case strings.Contains(args[1], "actions/runs?"):
			return []byte("77\n"), nil
		}
		return nil, nil
	}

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
	// Cancelled only for #1 and #2, each after its status read.
	var cancels []string
	for i, c := range gh {
		if strings.Contains(c, "/cancel") {
			cancels = append(cancels, c)
			if i < 2 || !strings.Contains(gh[i-2], "/status") {
				t.Fatalf("cancel without a status read before it: %v", gh)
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
}
