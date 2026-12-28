package gitwt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "base.txt")
	run("commit", "-m", "initial")
	return dir
}

func makeBranchCommit(t *testing.T, repo, wtDir, branch, file, content string) {
	t.Helper()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
		}
	}
	run(repo, "worktree", "add", "-b", branch, wtDir, "main")
	if err := os.WriteFile(filepath.Join(wtDir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wtDir, "add", file)
	run(wtDir, "commit", "-m", "commit "+branch)
}

func TestAssembleTrySingleMultiConflictDirtyAndIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := initTestRepo(t)
	wtA := filepath.Join(repo, WorktreeDir, "feat-a")
	wtB := filepath.Join(repo, WorktreeDir, "feat-b")
	wtC := filepath.Join(repo, WorktreeDir, "feat-conflict")
	makeBranchCommit(t, repo, wtA, "feat/a", "a.txt", "from a\n")
	makeBranchCommit(t, repo, wtB, "feat/b", "b.txt", "from b\n")
	makeBranchCommit(t, repo, wtC, "feat/conflict", "a.txt", "conflicting from c\n")

	wsID := "goal_a1b2c3d4e5f60708"

	// 1. Single branch still assembles into detached _try-<ws-short>, NEVER reusing wtA.
	res1, err := AssembleTry(ctx, TryAssembleReq{
		RepoDir:     repo,
		WorkspaceID: wsID,
		Branches:    []TryBranch{{ThreadID: "t_1", ChangeID: "c_1", ProjectName: "acme-wm", Branch: "feat/a", WorktreePath: wtA}},
	})
	if err != nil {
		t.Fatalf("1-branch assemble: %v", err)
	}
	if res1.WorktreePath == wtA || !IsTryWorktree(res1.WorktreePath) {
		t.Fatalf("expected detached _try worktree != wtA, got %s", res1.WorktreePath)
	}
	if _, err := os.Stat(filepath.Join(res1.WorktreePath, "a.txt")); err != nil {
		t.Fatalf("a.txt missing in _try worktree: %v", err)
	}
	// Main repo git status stays clean because exclude(common) was called.
	st, err := runGit(ctx, repo, "status", "--porcelain")
	if err != nil || strings.TrimSpace(st) != "" {
		t.Fatalf("main repo status polluted after _try creation: %q (%v)", st, err)
	}
	// gitwt.Facts explicitly skips _try-* worktrees.
	if f := Facts(res1.WorktreePath); f.Branch != "" || f.Head != "" || f.Path != "" {
		t.Fatalf("Facts must skip _try-* worktrees, got %+v", f)
	}

	// 2. Two branches combine sequentially into the same _try-<ws-short> cleanly.
	res2, err := AssembleTry(ctx, TryAssembleReq{
		RepoDir:     repo,
		WorkspaceID: wsID,
		Branches: []TryBranch{
			{ThreadID: "t_1", ChangeID: "c_1", ProjectName: "acme-wm", Branch: "feat/a", WorktreePath: wtA},
			{ThreadID: "t_2", ChangeID: "c_2", ProjectName: "acme-wm", Branch: "feat/b", WorktreePath: wtB},
		},
	})
	if err != nil {
		t.Fatalf("2-branch assemble: %v", err)
	}
	for _, f := range []string{"a.txt", "b.txt", "base.txt"} {
		if _, err := os.Stat(filepath.Join(res2.WorktreePath, f)); err != nil {
			t.Fatalf("%s missing in 2-branch _try worktree: %v", f, err)
		}
	}

	// 3. Conflict detection + clean abort naming (BranchA, BranchB, ConflictedFiles[]).
	_, err = AssembleTry(ctx, TryAssembleReq{
		RepoDir:     repo,
		WorkspaceID: wsID,
		Branches: []TryBranch{
			{ThreadID: "t_1", ChangeID: "c_1", ProjectName: "acme-wm", Branch: "feat/a", WorktreePath: wtA},
			{ThreadID: "t_3", ChangeID: "c_3", ProjectName: "acme-wm", Branch: "feat/conflict", WorktreePath: wtC},
		},
	})
	var ce *TryConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("expected TryConflictError, got %v", err)
	}
	if ce.BranchA != "feat/a" || ce.BranchB != "feat/conflict" || len(ce.ConflictedFiles) != 1 || ce.ConflictedFiles[0] != "a.txt" {
		t.Fatalf("unexpected conflict details: %+v", ce)
	}
	// Verify _try worktree was cleanly aborted (not left mid-merge).
	if st, _ := runGit(ctx, res2.WorktreePath, "status", "--porcelain"); st != "" {
		t.Fatalf("_try worktree dirty after conflict abort: %q", st)
	}

	// 4. Dirty single branch: refused without AllowDirtyHead, allowed with AllowDirtyHead=true.
	if err := os.WriteFile(filepath.Join(wtA, "uncommitted.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = AssembleTry(ctx, TryAssembleReq{
		RepoDir:     repo,
		WorkspaceID: wsID,
		Branches:    []TryBranch{{ThreadID: "t_1", ChangeID: "c_1", ProjectName: "acme-wm", Branch: "feat/a", WorktreePath: wtA}},
	})
	var de *TryDirtyError
	if !errors.As(err, &de) || de.MultiBranch {
		t.Fatalf("expected single-branch TryDirtyError, got %v", err)
	}
	if _, err := AssembleTry(ctx, TryAssembleReq{
		RepoDir:        repo,
		WorkspaceID:    wsID,
		Branches:       []TryBranch{{ThreadID: "t_1", ChangeID: "c_1", ProjectName: "acme-wm", Branch: "feat/a", WorktreePath: wtA}},
		AllowDirtyHead: true,
	}); err != nil {
		t.Fatalf("expected AllowDirtyHead=true to assemble committed HEAD: %v", err)
	}
	// Agent's uncommitted file is untouched in wtA and absent in _try!
	if _, err := os.Stat(filepath.Join(wtA, "uncommitted.txt")); err != nil {
		t.Fatal("agent's uncommitted file in wtA was touched")
	}
	if _, err := os.Stat(filepath.Join(res1.WorktreePath, "uncommitted.txt")); err == nil {
		t.Fatal("uncommitted file leaked into _try worktree")
	}

	// 5. Dirty multi-branch: ALWAYS refused even if AllowDirtyHead=true!
	_, err = AssembleTry(ctx, TryAssembleReq{
		RepoDir:     repo,
		WorkspaceID: wsID,
		Branches: []TryBranch{
			{ThreadID: "t_1", ChangeID: "c_1", ProjectName: "acme-wm", Branch: "feat/a", WorktreePath: wtA},
			{ThreadID: "t_2", ChangeID: "c_2", ProjectName: "acme-wm", Branch: "feat/b", WorktreePath: wtB},
		},
		AllowDirtyHead: true,
	})
	de = nil
	if !errors.As(err, &de) || !de.MultiBranch || !strings.Contains(de.Error(), "commit before combining branches") {
		t.Fatalf("expected multi-branch TryDirtyError, got %v", err)
	}

	// 6. Orphan GC skips active/busy _try worktrees and removes orphaned ones.
	removed := PruneOrphanTryWorktrees(ctx, []string{repo}, map[string]bool{TryWorktreeShort(wsID): true}, nil)
	if len(removed) != 0 {
		t.Fatalf("active _try worktree must not be pruned: %v", removed)
	}
	removed = PruneOrphanTryWorktrees(ctx, []string{repo}, map[string]bool{}, func(p string) bool { return p == res1.WorktreePath })
	if len(removed) != 0 {
		t.Fatalf("busy _try worktree must not be pruned: %v", removed)
	}
	removed = PruneOrphanTryWorktrees(ctx, []string{repo}, map[string]bool{}, nil)
	if len(removed) != 1 || removed[0] != res1.WorktreePath {
		t.Fatalf("expected orphan _try worktree to be pruned, got %v", removed)
	}
	if _, err := os.Stat(res1.WorktreePath); !os.IsNotExist(err) {
		t.Fatalf("_try worktree still exists after prune")
	}
}
