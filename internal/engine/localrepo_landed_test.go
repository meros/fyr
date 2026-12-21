package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/gitwt"
)

// gitIn runs git in dir for a test, and skips the test without git.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// openWorktreeChange opens change key on branch with a worktree Fyr makes in
// the thread's folder, as change_open {workspace: true} does.
func openWorktreeChange(t *testing.T, e *Engine, th, key, branch string) *core.Workspace {
	t.Helper()
	o := core.ChangeOpen{Key: key, Kind: core.KindCode, Title: key, Branch: branch}
	if err := e.openWorkspace(context.Background(), th, "", &o); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindChangeOpen, Thread: th, Args: core.ChangeOpenArgs{Open: o}}); err != nil {
		t.Fatal(err)
	}
	return o.Workspace
}

func phaseOf(e *Engine, th, key string) (core.Phase, string) {
	t, _ := e.Thread(th)
	c := core.FindChange(&t, key)
	return c.Phase, c.PhaseBy
}

// V0.local-repo-landed (1): in a repo with no remote, a change opened with
// a worktree gets a record of its branch against the local main, follows
// it, and lands when the branch is merged into main by a command the agent
// did not run (a Run card, another thread) and the thread's git is read.
func TestLocalRepoMergeLandsWorktreeChange(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "base")
	id := threadIn(t, e, root)
	ws := openWorktreeChange(t, e, id, "a", "fix/a")
	if ws.Repo != root {
		t.Fatalf("worktree repo %q, want the main checkout %q", ws.Repo, root)
	}
	gitIn(t, ws.Path, "commit", "-q", "--allow-empty", "-m", "work")
	folder := gitwt.Facts(root)
	e.observeGit(id, &folder)
	th, _ := e.Thread(id)
	c := core.FindChange(&th, "a")
	if c.Observed == "" || len(c.Revisions) == 0 {
		t.Fatalf("a worktree branch of a repo with no remote is not observed: %+v", c)
	}
	e.mu.Lock()
	rec := e.records[c.Observed]
	e.mu.Unlock()
	if rec == nil || core.RecordRepo(rec) != root || rec.Workspace.Base != "main" {
		t.Fatalf("record: %+v", rec)
	}
	if p, _ := phaseOf(e, id, "a"); p != core.PhaseWorking {
		t.Fatalf("before the merge: %s", p)
	}
	// The owner's Run card merges the branch into main; the branch stays.
	gitIn(t, root, "merge", "-q", "--no-ff", "-m", "merge fix/a", "fix/a")
	folder = gitwt.Facts(root)
	e.observeGit(id, &folder)
	if p, by := phaseOf(e, id, "a"); p != core.PhaseLanded || by != core.ByObserved {
		t.Fatalf("after the merge into main: %s by %s", p, by)
	}
}

// V0.local-repo-landed (2): a change opened while its repo had no remote
// (named by its folder, base HEAD) follows its worktree's record once a
// remote is added (named host/owner/name), and lands when its branch is
// merged locally and pushed to origin's main.
func TestRemoteAddedLaterStillLandsWorktreeChange(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	dir := t.TempDir()
	root, origin := filepath.Join(dir, "r"), filepath.Join(dir, "origin.git")
	os.MkdirAll(root, 0o755)
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "base")
	id := threadIn(t, e, root)
	ws := openWorktreeChange(t, e, id, "a", "fix/a")
	if th, _ := e.Thread(id); !slices.Contains(core.FindChange(&th, "a").Targets, "repo:"+root) {
		t.Fatalf("targets: %v", core.FindChange(&th, "a").Targets)
	}
	// The repo gets a remote after the change opened.
	gitIn(t, dir, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "remote", "add", "origin", origin)
	gitIn(t, root, "push", "-q", "origin", "main")
	gitIn(t, root, "remote", "set-head", "origin", "main")
	gitIn(t, ws.Path, "commit", "-q", "--allow-empty", "-m", "work")
	folder := gitwt.Facts(root)
	e.observeGit(id, &folder)
	th, _ := e.Thread(id)
	c := core.FindChange(&th, "a")
	want := "repo:" + gitwt.NormalizeRemote(origin)
	if c.Observed == "" || !slices.Contains(c.Targets, want) {
		t.Fatalf("not followed after the remote was added: observed %q targets %v", c.Observed, c.Targets)
	}
	gitIn(t, root, "merge", "-q", "--no-ff", "-m", "merge fix/a", "fix/a")
	gitIn(t, root, "push", "-q", "origin", "main")
	folder = gitwt.Facts(root)
	e.observeGit(id, &folder)
	if p, by := phaseOf(e, id, "a"); p != core.PhaseLanded || by != core.ByObserved {
		t.Fatalf("after the merge pushed to origin: %s by %s", p, by)
	}
}


// V0.local-repo-landed (3): a change that never followed the record of its
// worktree (it was opened before its repo had a remote, and an older Fyr
// did not match the two) while that record landed, lands at the thread's
// next git read. A change opened after the record landed does not.
func TestStuckChangeTakesItsLandedRecord(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	e.Git = &fakeGit{facts: map[string]core.GitFacts{}, ends: map[string][2]bool{}, unknown: map[string]bool{}}
	root := t.TempDir()
	wt := filepath.Join(root, ".claude", "worktrees", "fix-a")
	id := threadIn(t, e, root)
	open := func(key string) {
		ws := &core.Workspace{Repo: root, Path: wt, Branch: "fix/a", Base: "HEAD", MadeByFyr: true}
		if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindChangeOpen, Thread: id, Args: core.ChangeOpenArgs{Open: core.ChangeOpen{Key: key, Kind: core.KindCode, Title: key, Branch: "fix/a", Targets: []string{"repo:" + root}, Workspace: ws}}}); err != nil {
			t.Fatal(err)
		}
	}
	open("a")
	landedAt := readClock(now).Add(time.Hour)
	rec := &core.Change{ID: "c_rec", Key: core.ObservedKey("github.com/o/r", "fix/a"), Kind: core.KindCode, Title: "fix/a", Branch: "fix/a",
		Phase: core.PhaseLanded, PhaseBy: core.ByObserved, LandedAt: &landedAt, CreatedAt: landedAt, UpdatedAt: landedAt,
		Targets: []string{"repo:github.com/o/r"}, Workspace: &core.Workspace{Repo: "github.com/o/r", Path: wt, Branch: "fix/a", Base: "origin/HEAD", Head: "a1"},
		Revisions: []core.Revision{{ID: "a1", By: core.ByObserved}}, Done: &core.DoneMark{At: landedAt, By: core.ByObserved, Reason: "merged"}}
	e.mu.Lock()
	e.records[rec.ID] = rec
	e.threads[id].Refs = append(e.threads[id].Refs, core.Ref{ID: rec.ID, Repo: "github.com/o/r", Branch: "fix/a", Ended: true})
	e.refIdx = nil
	e.mu.Unlock()
	setClock(now, landedAt.Add(time.Hour))
	open("b") // new work on the branch after it landed
	e.observeGit(id, nil)
	if p, by := phaseOf(e, id, "a"); p != core.PhaseLanded || by != core.ByObserved {
		t.Fatalf("the stuck change: %s by %s", p, by)
	}
	if p, _ := phaseOf(e, id, "b"); p != core.PhaseWorking {
		t.Fatalf("a change opened after the landing: %s", p)
	}
}
