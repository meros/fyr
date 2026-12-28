package engine

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// ownWorking is a thread whose change_open change no host record follows: the
// branch was never seen ahead of its base at a run's end, and its worktree is
// gone.
func ownWorking(id, cwd string, at time.Time, settled bool) *core.Thread {
	th := settledAt(id, cwd, at)
	if !settled {
		th.Settle = core.Settle{}
	}
	th.Changes = []core.Change{{ID: "c-" + id, Key: "k", Kind: core.KindCode, Title: "Fix", Branch: "b-" + id, Phase: core.PhaseWorking,
		PhaseBy: core.ByAgent, Targets: []string{"repo:" + cwd}, CreatedAt: at.Add(-time.Hour), UpdatedAt: at.Add(-time.Hour),
		Workspace: &core.Workspace{Repo: cwd, Path: filepath.Join(cwd, "wt-"+id), Branch: "b-" + id, Base: "HEAD", MadeByFyr: true}}}
	return th
}

// the git pass reads the branches of settled
// threads' own changes (V0.landed-by-proof): a proven merge lands the
// change, a gone branch abandons it, a branch with work left keeps it
// working, and a live thread's gone branch (maybe not made yet) ends
// nothing. The settled threads stay settled and keep their
// place in the owner's list.
func TestGitPassEndsSettledThreadsOwnChanges(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil,
		ownWorking("t_gone", cwd, coldT0, true), ownWorking("t_merged", cwd, coldT0, true),
		ownWorking("t_keep", cwd, coldT0, true), ownWorking("t_live", cwd, now.Add(-time.Minute), false))
	g := &fakeGit{facts: map[string]core.GitFacts{}, ends: map[string][2]bool{}, unknown: map[string]bool{}}
	r.e.Git = g
	g.facts[cwd] = core.GitFacts{Repo: "github.com/acme/app", Path: cwd, Branch: "main", Base: "origin/main"}
	for _, id := range []string{"t_gone", "t_merged", "t_keep", "t_live"} {
		g.unknown[filepath.Join(cwd, "wt-"+id)] = true
	}
	g.end(cwd, "b-t_gone", true, false)
	g.end(cwd, "b-t_merged", true, true)
	g.end(cwd, "b-t_live", true, false)
	r.e.sweepGoalGit()
	for id, want := range map[string]core.Phase{"t_gone": core.PhaseAbandoned, "t_merged": core.PhaseLanded, "t_keep": core.PhaseWorking, "t_live": core.PhaseWorking} {
		th, _, ok := r.e.Shown(id)
		if !ok {
			t.Fatalf("%s gone", id)
		}
		c := core.FindChange(&th, "c-"+id)
		if c.Phase != want {
			t.Errorf("%s: phase %s, want %s", id, c.Phase, want)
		}
		if want != core.PhaseWorking && (c.PhaseBy != core.ByObserved || !c.IsDone() || core.ListedOpen(c)) {
			t.Errorf("%s: by %s done %v listed %v", id, c.PhaseBy, c.IsDone(), core.ListedOpen(c))
		}
		if id != "t_live" && (th.Settle.At == nil || !th.ActivityAt.Equal(coldT0)) {
			t.Errorf("%s: settled %v activity %v", id, th.Settle.At, th.ActivityAt)
		}
	}
}

// a cold settled thread that references a
// host record still in flight is read too: the record lands when its branch
// merged, and the thread hears of it.
func TestGitPassReadsColdThreadsRecords(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	wt := filepath.Join(cwd, "wt-rec")
	th := settledAt("t_cold", cwd, coldT0)
	th.Refs = []core.Ref{{ID: "c_rec", Repo: "github.com/acme/app", Branch: "b-rec"}}
	rec := &core.Change{ID: "c_rec", Key: core.ObservedKey("github.com/acme/app", "b-rec"), Kind: core.KindCode, Title: "b-rec", Branch: "b-rec",
		Targets: []string{"repo:github.com/acme/app"}, Phase: core.PhaseWorking, PhaseBy: core.ByObserved, CreatedAt: coldT0, UpdatedAt: coldT0,
		Revisions: []core.Revision{{ID: "r1", By: core.ByObserved, At: coldT0}},
		Workspace: &core.Workspace{Repo: "github.com/acme/app", Path: wt, Branch: "b-rec", Base: "origin/main", Head: "r1"}}
	st, err := store.Open(filepath.Join(t.TempDir(), "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Write(func(tx *store.Tx) error {
		if err := tx.PutChange(rec); err != nil {
			return err
		}
		if err := tx.PutThread(th); err != nil {
			return err
		}
		return tx.PutView(&core.View{User: core.Owner, Entity: th.ID, SeenAt: th.UpdatedAt})
	}); err != nil {
		t.Fatal(err)
	}
	r := &coldRig{t: t, st: st, now: &now}
	r.e = New(st)
	r.e.SetNow(func() time.Time { return readClock(r.now) })
	r.e.ColdAfter = coldWeek
	if err := r.e.Load(); err != nil {
		t.Fatal(err)
	}
	if !r.isCold("t_cold") {
		t.Fatal("not cold")
	}
	g := &fakeGit{facts: map[string]core.GitFacts{}, ends: map[string][2]bool{}, unknown: map[string]bool{}}
	r.e.Git = g
	g.end(wt, "b-rec", false, true)
	r.e.sweepGoalGit()
	r.e.mu.Lock()
	got := r.e.records["c_rec"]
	r.e.mu.Unlock()
	if got.Phase != core.PhaseLanded {
		t.Fatalf("record: %s", got.Phase)
	}
	shown, _, _ := r.e.Shown("t_cold")
	if len(shown.Refs) != 1 || !shown.Refs[0].Ended {
		t.Fatalf("the thread's reference: %+v", shown.Refs)
	}
}
