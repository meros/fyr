package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

func tipOf(c string) string { return strings.Repeat(c, 40) }

// leftRig is a host with settled threads whose own changes are on branches
// that are still there: git finds neither a merge nor a gone branch.
func leftRig(t *testing.T, now time.Time, cwd string, ths ...*core.Thread) (*coldRig, *fakeGit) {
	t.Helper()
	g := &fakeGit{facts: map[string]core.GitFacts{}, ends: map[string][2]bool{}, unknown: map[string]bool{}, left: map[string]core.BranchLeft{}}
	g.facts[cwd] = core.GitFacts{Repo: "github.com/acme/app", Path: cwd, Branch: "main", Base: "origin/main"}
	for _, th := range ths {
		g.unknown[filepath.Join(cwd, "wt-"+th.ID)] = true
		for i := range th.Changes {
			if w := th.Changes[i].Workspace; w != nil {
				w.Repo = "github.com/acme/app"
			}
		}
	}
	r := newColdRig(t, now, coldWeek, nil, ths...)
	r.e.Git = g
	return r, g
}

func (r *coldRig) phase(id string) core.Phase {
	r.t.Helper()
	th, _, ok := r.e.Shown(id)
	if !ok {
		r.t.Fatalf("%s gone", id)
	}
	return core.FindChange(&th, "c-"+id).Phase
}

func (r *coldRig) pass() {
	r.e.mu.Lock()
	r.e.goalGitAt = time.Time{}
	r.e.mu.Unlock()
	r.e.sweepGoalGit()
}

// a settled thread's branch that holds nothing ends its change as abandoned
// (V0.settled-open-changes). One whose worktree has uncommitted changes, one
// git cannot read and a live thread's new, still empty branch stay open.
func TestGitPassAbandonsEmptyBranches(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r, g := leftRig(t, now, cwd, ownWorking("t_empty", cwd, coldT0, true), ownWorking("t_dirty", cwd, coldT0, true),
		ownWorking("t_blind", cwd, coldT0, true), ownWorking("t_live", cwd, now.Add(-time.Minute), false))
	g.left["b-t_empty"] = core.BranchLeft{Tip: tipOf("a")}
	g.left["b-t_dirty"] = core.BranchLeft{Tip: tipOf("a"), Dirty: 5}
	g.left["b-t_live"] = core.BranchLeft{Tip: tipOf("a")}
	r.e.sweepGoalGit()
	r.e.observeGit("t_live", nil)
	for id, want := range map[string]core.Phase{"t_empty": core.PhaseAbandoned, "t_dirty": core.PhaseWorking, "t_blind": core.PhaseWorking, "t_live": core.PhaseWorking} {
		if got := r.phase(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
		if th, _, _ := r.e.Shown(id); id != "t_live" && (th.Settle.At == nil || !th.ActivityAt.Equal(coldT0)) {
			t.Errorf("%s: settled %v activity %v", id, th.Settle.At, th.ActivityAt)
		}
	}
	th, _, _ := r.e.Shown("t_dirty")
	if l := core.ChangeLine(&th, &th.Changes[0]); !strings.HasSuffix(l, "open, thread settled · 5 files changed, not committed") {
		t.Errorf("line: %s", l)
	}
}

// a branch whose tip is the head of a merged PR lands its change
// (V0.settled-open-changes): from a PR another thread's change has, without
// GitHub, else from one read for every branch left. A branch that no merged
// PR has is not asked again the same day, and one with uncommitted changes
// is not asked at all.
func TestGitPassLandsMergedHeads(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	other := settledAt("t_other", cwd, coldT0) // cold, with a merged PR
	other.Changes[0].PR.Head = tipOf("a")
	foreign := settledAt("t_foreign", cwd, coldT0) // the same commit in another repo is no proof
	foreign.Changes[0].PR.Repo, foreign.Changes[0].PR.Head = "acme/fork", tipOf("d")
	r, g := leftRig(t, now, cwd, other, foreign, ownWorking("t_known", cwd, coldT0, true), ownWorking("t_asked", cwd, coldT0, true),
		ownWorking("t_open", cwd, coldT0, true), ownWorking("t_dirty", cwd, coldT0, true))
	g.left["b-t_known"] = core.BranchLeft{Tip: tipOf("a"), Ahead: 4, Unpushed: 4}
	g.left["b-t_asked"] = core.BranchLeft{Tip: tipOf("c"), Ahead: 4, Unpushed: 4}
	g.left["b-t_open"] = core.BranchLeft{Tip: tipOf("d"), Ahead: 2, Unpushed: 2}
	g.left["b-t_dirty"] = core.BranchLeft{Tip: tipOf("c"), Ahead: 4, Dirty: 1}
	var asked [][]core.RepoCommit
	fail := true
	r.e.Forge = &fakeForge{e: r.e, t: t, mergedHeads: func(_ context.Context, cs []core.RepoCommit) (map[core.RepoCommit]bool, error) {
		asked = append(asked, slices.Clone(cs))
		if fail {
			return nil, errors.New("offline")
		}
		return map[core.RepoCommit]bool{{Repo: "acme/app", SHA: tipOf("c")}: true}, nil
	}}
	r.pass()
	if len(asked) != 1 || len(asked[0]) != 2 {
		t.Fatalf("asked %v", asked)
	}
	if a, b := r.phase("t_known"), r.phase("t_asked"); a != core.PhaseLanded || b != core.PhaseWorking {
		t.Fatalf("known %s, asked while offline %s", a, b)
	}
	r.pass()
	if len(asked) != 1 {
		t.Fatalf("a failed read is asked again at once: %v", asked)
	}
	fail = false
	*r.now = now.Add(forgeAskRetry)
	r.pass()
	if len(asked) != 2 {
		t.Fatalf("asked %v", asked)
	}
	for id, want := range map[string]core.Phase{"t_asked": core.PhaseLanded, "t_open": core.PhaseWorking, "t_dirty": core.PhaseWorking} {
		if got := r.phase(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	r.pass()
	if len(asked) != 2 {
		t.Fatalf("a branch GitHub answered for is asked again: %v", asked)
	}
	// A new commit is a new question.
	g.left["b-t_open"] = core.BranchLeft{Tip: tipOf("e"), Ahead: 3, Unpushed: 3}
	r.pass()
	if len(asked) != 3 || len(asked[2]) != 1 || asked[2][0].SHA != tipOf("e") {
		t.Fatalf("asked %v", asked)
	}
}

// a host record ends the same way, and only when every thread that shows it
// is settled (V0.settled-open-changes). The threads keep their place.
func TestGitPassEndsLeftRecords(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	rec := func(id string) *core.Change {
		return &core.Change{ID: "c_" + id, Key: core.ObservedKey("github.com/acme/app", id), Kind: core.KindCode, Title: id, Branch: id,
			Targets: []string{"repo:github.com/acme/app"}, Phase: core.PhaseWorking, PhaseBy: core.ByObserved, CreatedAt: coldT0, UpdatedAt: coldT0,
			Revisions: []core.Revision{{ID: tipOf("c")[:8], By: core.ByObserved, At: coldT0}},
			Workspace: &core.Workspace{Repo: "github.com/acme/app", Path: filepath.Join(cwd, id), Branch: id, Base: "origin/main"}}
	}
	ref := func(id string) core.Ref { return core.Ref{ID: "c_" + id, Repo: "github.com/acme/app", Branch: id} }
	settled := settledAt("t_settled", cwd, coldT0)
	settled.ProjectID, settled.ProjectManual = "p1", true
	settled.Refs = []core.Ref{ref("squashed"), ref("shared"), ref("bare")}
	settled.Changes = []core.Change{{ID: "c-own", Key: "own", Kind: core.KindCode, Title: "Own", Branch: "squashed", Phase: core.PhaseWorking, PhaseBy: core.ByAgent,
		Targets: []string{"repo:github.com/acme/app"}, Observed: "c_squashed", CreatedAt: coldT0, UpdatedAt: coldT0}}
	live := settledAt("t_live", t.TempDir(), now.Add(-time.Minute))
	live.ProjectID, live.ProjectManual = "p1", true
	live.Settle, live.Changes, live.Refs = core.Settle{}, nil, []core.Ref{ref("shared")}
	st, err := store.Open(filepath.Join(t.TempDir(), "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Write(func(tx *store.Tx) error {
		if err := tx.PutProject(&core.Project{ID: "p1", Name: "app", Folder: cwd}); err != nil {
			return err
		}
		for _, id := range []string{"squashed", "shared", "bare"} {
			if err := tx.PutChange(rec(id)); err != nil {
				return err
			}
		}
		if err := tx.PutThread(settled); err != nil {
			return err
		}
		return tx.PutThread(live)
	}); err != nil {
		t.Fatal(err)
	}
	e := New(st)
	e.SetNow(func() time.Time { return now })
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	e.Git = &fakeGit{facts: map[string]core.GitFacts{}, ends: map[string][2]bool{}, unknown: map[string]bool{}, left: map[string]core.BranchLeft{
		"squashed": {Tip: tipOf("c"), Ahead: 4, Unpushed: 4}, "shared": {Tip: tipOf("c"), Ahead: 4, Unpushed: 4}, "bare": {Tip: tipOf("a")}}}
	e.Forge = &fakeForge{e: e, t: t, mergedHeads: func(context.Context, []core.RepoCommit) (map[core.RepoCommit]bool, error) {
		return map[core.RepoCommit]bool{{Repo: "acme/app", SHA: tipOf("c")}: true}, nil
	}}
	// Before the pass, an agent's list says which of them nobody works on; the
	// one a live thread shows too is work.
	list, isErr := callAs(t, e, "t_live", "change_list", map[string]any{"scope": "project"})
	for _, l := range strings.Split(list, "\n") {
		for id, want := range map[string]string{"bare": "open, thread settled", "own": "open, thread settled", "shared": "working"} {
			if strings.HasPrefix(l, "c_"+id+" ") || strings.HasPrefix(l, "c-"+id+" ") {
				if !strings.Contains(l, " · "+want) {
					t.Errorf("%s, want %q", l, want)
				}
			}
		}
	}
	if isErr || !strings.HasPrefix(list, "3 open.") {
		t.Errorf("list: %s", list)
	}
	e.sweepGoalGit()
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, want := range map[string]core.Phase{"squashed": core.PhaseLanded, "bare": core.PhaseAbandoned, "shared": core.PhaseWorking} {
		if got := e.records["c_"+id].Phase; got != want {
			t.Errorf("record %s: %s, want %s", id, got, want)
		}
	}
	th := e.threads["t_settled"]
	if c := core.FindChange(th, "c-own"); c.Phase != core.PhaseLanded {
		t.Errorf("the change that follows the record: %s", c.Phase)
	}
	if th.Settle.At == nil || !th.ActivityAt.Equal(coldT0) {
		t.Errorf("settled %v activity %v", th.Settle.At, th.ActivityAt)
	}
}
