package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/testkit/fakebin"
)

// change_open {workspace: true} makes a worktree per
// change, so one thread runs two changes without sharing a working tree;
// the same key finds the same worktree; after starts the branch from the
// change it builds on; the change carries the workspace with MadeByFyr.
func TestChangeOpenMakesAWorktreePerChange(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	repo := filepath.Join(t.TempDir(), "repo")
	git := func(d string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = d
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Skipf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	os.MkdirAll(repo, 0o755)
	git(repo, "init", "-q", "-b", "main")
	git(repo, "commit", "-q", "--allow-empty", "-m", "base")
	r := h.cmd("thread.create", "", core.Args{"cwd": filepath.Dir(repo), "text": "x"})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	id := r.ThreadID
	h.wait(id, "done", state(core.Done))
	call := func(a map[string]any) (string, bool) { return callAs(t, h.e, id, "change_open", a) }

	if out, isErr := call(map[string]any{"title": "A", "workspace": true}); !isErr || !strings.Contains(out, "branch") {
		t.Fatalf("no branch: %s", out)
	}
	if out, isErr := call(map[string]any{"title": "A", "branch": "feat/a", "workspace": true}); !isErr || !strings.Contains(out, "not in a git repo") {
		t.Fatalf("the thread's folder holds repos but is not one: %s", out)
	}
	out, isErr := call(map[string]any{"title": "A", "branch": "feat/a", "repo": "repo", "workspace": true})
	pathA := filepath.Join(repo, ".claude", "worktrees", "feat-a")
	if isErr || !strings.Contains(out, "Opened change") || !strings.Contains(out, pathA) {
		t.Fatalf("open A: %s", out)
	}
	a := changeOf(h, id, "repo:feat/a")
	if a == nil || a.Workspace == nil || a.Workspace.Path != pathA || !a.Workspace.MadeByFyr || a.Branch != "feat/a" || len(a.Targets) != 1 {
		t.Fatalf("change A: %+v", a)
	}
	git(pathA, "commit", "-q", "--allow-empty", "-m", "a1")

	if out, _ := call(map[string]any{"title": "A", "branch": "feat/a", "repo": "repo", "workspace": true}); !strings.Contains(out, "Found") || !strings.Contains(out, pathA) {
		t.Fatalf("again: %s", out)
	}
	out, isErr = call(map[string]any{"key": "b", "title": "B", "branch": "feat/b", "repo": repo, "after": []any{"repo:feat/a"}, "workspace": true})
	pathB := filepath.Join(repo, ".claude", "worktrees", "feat-b")
	if isErr || !strings.Contains(out, pathB) || !strings.Contains(out, "from feat/a") {
		t.Fatalf("open B: %s", out)
	}
	if git(pathB, "rev-parse", "HEAD") != git(pathA, "rev-parse", "HEAD") {
		t.Fatal("B did not start from A's branch")
	}
	if b := changeOf(h, id, "b"); b == nil || b.Workspace == nil || b.Workspace.Path != pathB || len(b.After) != 1 {
		t.Fatalf("change B: %+v", b)
	}
	if out, isErr := call(map[string]any{"key": "c", "title": "C", "branch": "feat/c", "repo": repo, "after": []any{"nope"}, "workspace": true}); !isErr {
		t.Fatalf("after an unknown change: %s", out)
	}
}

// a worktree that went is made
// again on the same key, and the change points at it; a kind that is not
// code makes no worktree.
func TestChangeOpenMakesAGoneWorktreeAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	repo := filepath.Join(t.TempDir(), "repo")
	git := func(d string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = d
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(repo, 0o755)
	git(repo, "init", "-q", "-b", "main")
	git(repo, "commit", "-q", "--allow-empty", "-m", "base")
	r := h.cmd("thread.create", "", core.Args{"cwd": repo, "text": "x"})
	id := r.ThreadID
	h.wait(id, "done", state(core.Done))
	call := func(a map[string]any) (string, bool) { return callAs(t, h.e, id, "change_open", a) }
	if out, isErr := call(map[string]any{"title": "I", "kind": "infra", "branch": "feat/i", "workspace": true}); !isErr {
		t.Fatalf("infra: %s", out)
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude", "worktrees", "feat-i")); err == nil {
		t.Fatal("a refused change made a worktree")
	}
	path := filepath.Join(repo, ".claude", "worktrees", "feat-a")
	if out, isErr := call(map[string]any{"title": "A", "branch": "feat/a", "workspace": true}); isErr {
		t.Fatalf("open: %s", out)
	}
	git(repo, "worktree", "remove", path)
	if out, isErr := call(map[string]any{"title": "A", "branch": "feat/a", "workspace": true}); isErr || !strings.Contains(out, "Fyr made its worktree at "+path) {
		t.Fatalf("again: %s", out)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("not made again")
	}
	if c := changeOf(h, id, "feat/a"); c.Workspace == nil || c.Workspace.Path != path || !c.Workspace.MadeByFyr {
		t.Fatalf("change: %+v", c.Workspace)
	}
}

// change_open answers with the worktree while the
// repo's post-checkout hook still runs, records the change, and says so; asked
// again after the hook, it finds the same change and says nothing of a hook.
func TestChangeOpenDoesNotWaitForASlowHook(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	repo, gate := filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "go")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(repo, 0o755)
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	hooks := filepath.Join(repo, ".git", "hooks")
	os.MkdirAll(hooks, 0o755)
	hook := "#!/bin/sh\ni=0\nwhile [ ! -e '" + gate + "' ] && [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done\n"
	fakebin.Write(t, filepath.Join(hooks, "post-checkout"), hook)
	t.Cleanup(func() { os.WriteFile(gate, nil, 0o644) })
	r := h.cmd("thread.create", "", core.Args{"cwd": repo, "text": "x"})
	id := r.ThreadID
	h.wait(id, "done", state(core.Done))
	open := map[string]any{"title": "A", "branch": "feat/a", "workspace": true}
	out, isErr := callAs(t, h.e, id, "change_open", open)
	path := filepath.Join(repo, ".claude", "worktrees", "feat-a")
	if isErr || !strings.Contains(out, path) || !strings.Contains(out, "hook still runs") {
		t.Fatalf("open: %s", out)
	}
	if c := changeOf(h, id, "feat/a"); c == nil || c.Workspace == nil || !c.Workspace.MadeByFyr {
		t.Fatalf("change: %+v", c)
	}
	os.WriteFile(gate, nil, 0o644)
	for end := time.Now().Add(20 * time.Second); hookRunning(path); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the hook did not end")
		}
	}
	if out, isErr := callAs(t, h.e, id, "change_open", open); isErr || !strings.Contains(out, "Found") || !strings.Contains(out, path) || strings.Contains(out, "hook") {
		t.Fatalf("again: %s", out)
	}
}

// V0.multi-repo-hygiene: goal-namespaced worktrees, cross-thread collision
// refusal, multi-repo key disambiguation (<repoBase>:<branch>), project param
// resolution, and worktree/workspace alias.
func TestChangeOpenMultiRepoAndWorktreeCollision(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	root := t.TempDir()
	wmRepo := filepath.Join(root, "acme-wm")
	barRepo := filepath.Join(root, "acme-bar")
	initRepo := func(dir string) {
		t.Helper()
		os.MkdirAll(dir, 0o755)
		for _, args := range [][]string{
			{"init", "-q", "-b", "main"},
			{"commit", "-q", "--allow-empty", "-m", "base"},
		} {
			cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Skipf("git %v: %v %s", args, err, out)
			}
		}
	}
	initRepo(wmRepo)
	initRepo(barRepo)

	wmProj := newProject(t, h, core.Args{"name": "acme-wm", "folder": wmRepo})
	barProj := newProject(t, h, core.Args{"name": "acme-bar", "folder": barRepo})
	noFolderProj := newProject(t, h, core.Args{"name": "no-folder"})
	_ = wmProj

	// Thread 1 starts a goal in acme-wm.
	r1 := h.cmd("thread.create", "", core.Args{"cwd": wmRepo, "text": "wm work", "goal": true})
	if !r1.OK {
		t.Fatalf("create t1: %+v", r1)
	}
	t1 := r1.ThreadID
	h.wait(t1, "t1 done", state(core.Done))
	g1 := h.e.goalOf(t1)
	if g1 == nil {
		t.Fatal("t1 has no goal")
	}

	// Thread 1 opens feat/style using canonical worktree: true -> goal-namespaced path.
	out, isErr := callAs(t, h.e, t1, "change_open", map[string]any{"title": "WM style", "branch": "feat/style", "worktree": true})
	wantWMPath := filepath.Join(wmRepo, ".claude", "worktrees", goalShort(g1.ID)+"-feat-style")
	if isErr || !strings.Contains(out, wantWMPath) {
		t.Fatalf("t1 open: isErr=%v out=%s", isErr, out)
	}
	// Same thread re-calling change_open remains idempotent.
	if out, isErr := callAs(t, h.e, t1, "change_open", map[string]any{"title": "WM style", "branch": "feat/style", "worktree": true}); isErr || !strings.Contains(out, "Found") || !strings.Contains(out, wantWMPath) {
		t.Fatalf("t1 idempotent: isErr=%v out=%s", isErr, out)
	}

	// Thread 2 (active, outside or in another goal) trying the same branch in acme-wm is refused!
	r2 := h.cmd("thread.create", "", core.Args{"cwd": wmRepo, "text": "parallel work", "goal": true})
	if !r2.OK {
		t.Fatalf("create t2: %+v", r2)
	}
	t2 := r2.ThreadID
	h.wait(t2, "t2 done", state(core.Done))
	if out, isErr := callAs(t, h.e, t2, "change_open", map[string]any{"title": "Dup", "branch": "feat/style", "worktree": true}); !isErr || !strings.Contains(out, "already checked out by another thread") {
		t.Fatalf("t2 collision: isErr=%v out=%s", isErr, out)
	}
	// Also refused for main, which is checked out at t1's Cwd.
	if out, isErr := callAs(t, h.e, t2, "change_open", map[string]any{"title": "Main", "branch": "main", "worktree": true}); !isErr || !strings.Contains(out, "already checked out by another thread") {
		t.Fatalf("t2 cwd collision: isErr=%v out=%s", isErr, out)
	}

	// Thread 1 opens the SAME branch name feat/style in acme-bar via project param (by name).
	out, isErr = callAs(t, h.e, t1, "change_open", map[string]any{"title": "Bar style", "branch": "feat/style", "project": "acme-bar", "worktree": true})
	wantBarPath := filepath.Join(barRepo, ".claude", "worktrees", goalShort(g1.ID)+"-feat-style")
	if isErr || !strings.Contains(out, "Opened change") || !strings.Contains(out, wantBarPath) {
		t.Fatalf("t1 bar open: isErr=%v out=%s", isErr, out)
	}
	cBar := changeOf(h, t1, "acme-bar:feat/style")
	if cBar == nil || cBar.Workspace == nil || cBar.Workspace.Path != wantBarPath {
		t.Fatalf("bar change missing or wrong key/path: %+v", cBar)
	}
	// Unknown project and no-folder project fail cleanly.
	if out, isErr := callAs(t, h.e, t1, "change_open", map[string]any{"title": "X", "branch": "feat/x", "project": "nope", "worktree": true}); !isErr || !strings.Contains(out, "no project") {
		t.Fatalf("unknown project: isErr=%v out=%s", isErr, out)
	}
	if out, isErr := callAs(t, h.e, t1, "change_open", map[string]any{"title": "X", "branch": "feat/x", "project": noFolderProj, "worktree": true}); !isErr || !strings.Contains(out, "no folder") {
		t.Fatalf("no folder project: isErr=%v out=%s", isErr, out)
	}
	// Re-calling t1's original acme-wm change (after acme-bar was added!) stays idempotent and keeps MadeByFyr.
	if out, isErr := callAs(t, h.e, t1, "change_open", map[string]any{"title": "WM style", "branch": "feat/style", "worktree": true}); isErr || !strings.Contains(out, "Found") {
		t.Fatalf("t1 re-open after second repo: isErr=%v out=%s", isErr, out)
	}
	if cWM := changeOf(h, t1, "feat/style"); cWM == nil || cWM.Workspace == nil || !cWM.Workspace.MadeByFyr {
		t.Fatalf("t1 wm change lost MadeByFyr: %+v", cWM)
	}

	// Thread 3 starts in acme-wm, first opens feat/sync in acme-bar (by project ID),
	// then opens feat/sync in acme-wm with no repo/project -> key defaults to "acme-wm:feat/sync"!
	r3 := h.cmd("thread.create", "", core.Args{"cwd": wmRepo, "text": "sync work"})
	t3 := r3.ThreadID
	h.wait(t3, "t3 done", state(core.Done))
	if out, isErr := callAs(t, h.e, t3, "change_open", map[string]any{"title": "Bar sync", "branch": "feat/sync", "project": barProj, "workspace": true}); isErr || !strings.Contains(out, "Opened change") {
		t.Fatalf("t3 bar sync (hidden workspace alias): isErr=%v out=%s", isErr, out)
	}
	if out, isErr := callAs(t, h.e, t3, "change_open", map[string]any{"title": "WM sync", "branch": "feat/sync", "worktree": true}); isErr || !strings.Contains(out, "Opened change") {
		t.Fatalf("t3 wm sync: isErr=%v out=%s", isErr, out)
	}
	if changeOf(h, t3, "acme-bar:feat/sync") == nil || changeOf(h, t3, "acme-wm:feat/sync") == nil {
		th3, _ := h.e.Thread(t3)
		t.Fatalf("expected both repo-prefixed keys on t3, got %+v", th3.Changes)
	}

	// Settling t1 releases ownership so t2 can check out feat/style.
	if r := h.cmd("thread.settle", t1, nil); !r.OK {
		t.Fatalf("settle t1: %+v", r)
	}
	if out, isErr := callAs(t, h.e, t2, "change_open", map[string]any{"title": "Takeover", "branch": "feat/style", "worktree": true}); isErr || !strings.Contains(out, wantWMPath) {
		t.Fatalf("t2 after t1 settled: isErr=%v out=%s", isErr, out)
	}
}
