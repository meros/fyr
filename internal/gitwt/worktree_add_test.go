package gitwt

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// slowHook gives work a post-checkout hook that waits for a file, and returns
// what lets it end. The hook writes hook-ran in the worktree when it does.
func slowHook(t *testing.T, work string) (release func()) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "go")
	hook := "#!/bin/sh\ni=0\nwhile [ ! -e '" + gate + "' ] && [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done\ntouch hook-ran\n"
	if err := os.WriteFile(filepath.Join(work, ".git", "hooks", "post-checkout"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	release = func() { os.WriteFile(gate, nil, 0o644) }
	t.Cleanup(release)
	return release
}

func hookEnds(t *testing.T, path string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); HookRunning(path); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the hook did not end")
		}
	}
	if _, err := os.Stat(filepath.Join(path, "hook-ran")); err != nil {
		t.Fatalf("the hook was cut short: %v", err)
	}
}

func shortGrace(t *testing.T) {
	was := hookGrace
	hookGrace = 0
	t.Cleanup(func() { hookGrace = was })
}

// V0.worktree-slow-hook: the call returns the checked-out worktree while the
// hook runs, and the hook ends in its own time after the call.
func TestASlowHookDoesNotHoldTheWorktree(t *testing.T) {
	work, run := gitRepo(t)
	shortGrace(t)
	release := slowHook(t, work)
	ctx, cancel := context.WithCancel(context.Background())
	ws, err := MakeWorktree(ctx, WorktreeReq{Dir: work, Branch: "feat/a"})
	if err != nil {
		t.Fatal(err)
	}
	if !ws.MadeByFyr || run(ws.Path, "branch", "--show-current") != "feat/a" || !HookRunning(ws.Path) {
		t.Fatalf("%+v, hook running %v", ws, HookRunning(ws.Path))
	}
	cancel() // the tool call is over
	release()
	hookEnds(t, ws.Path)
	// Claimed: the branch is simply checked out for any later call.
	if again, err := MakeWorktree(context.Background(), WorktreeReq{Dir: work, Branch: "feat/a"}); err != nil || again.Path != ws.Path || again.MadeByFyr {
		t.Fatalf("again: %+v %v", again, err)
	}
}

// V0.worktree-slow-hook: a call that gave up leaves git running, and the retry
// returns that worktree as the one Fyr made.
func TestARetryGetsTheWorktreeOfACallThatGaveUp(t *testing.T) {
	work, run := gitRepo(t)
	hookGrace = time.Hour // the first call never sees the end of the hook
	t.Cleanup(func() { hookGrace = 3 * time.Second })
	release := slowHook(t, work)
	path := filepath.Join(work, WorktreeDir, "feat-a")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for !checkoutDone(path) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	if ws, err := MakeWorktree(ctx, WorktreeReq{Dir: work, Branch: "feat/a"}); err == nil {
		t.Fatalf("returned %+v with its call gone", ws)
	}
	release()
	ws, err := MakeWorktree(context.Background(), WorktreeReq{Dir: work, Branch: "feat/a"})
	if err != nil || ws.Path != path || !ws.MadeByFyr || ws.Base != "origin/main" {
		t.Fatalf("retry: %+v %v", ws, err)
	}
	hookEnds(t, path)
	if run(path, "branch", "--show-current") != "feat/a" {
		t.Fatal("not on feat/a")
	}
}

// V0.worktree-slow-hook: git's own refusal still reaches the caller, and a
// hook that fails does not undo the worktree.
func TestAFailedAddAndAFailedHook(t *testing.T) {
	work, _ := gitRepo(t)
	if err := os.WriteFile(filepath.Join(work, ".git", "hooks", "post-checkout"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ws, err := MakeWorktree(context.Background(), WorktreeReq{Dir: work, Branch: "feat/a"}); err != nil || !ws.MadeByFyr {
		t.Fatalf("a failed hook: %+v %v", ws, err)
	}
	// feat/a is a branch, so feat/a/b cannot be one.
	for range 2 {
		if ws, err := MakeWorktree(context.Background(), WorktreeReq{Dir: work, Branch: "feat/a/b"}); err == nil {
			t.Fatalf("made %+v", ws)
		}
	}
}
