package sweep

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/gitwt"
)

func TestSweepWorktreesSkipsTryWorktrees(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	run := func(dir string, args ...string) {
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
	run(repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", "f.txt")
	run(repo, "commit", "-m", "init")

	// Assemble a detached _try-* worktree.
	res, err := gitwt.AssembleTry(context.Background(), gitwt.TryAssembleReq{
		RepoDir:     repo,
		WorkspaceID: "goal_deadbeef12345678",
		Branches:    []gitwt.TryBranch{{ThreadID: "t_1", ChangeID: "c_1", Branch: "main", WorktreePath: repo}},
	})
	if err != nil {
		t.Fatalf("AssembleTry: %v", err)
	}

	// Run SweepWorktrees with Auto: true and far-future clock so any normal
	// worktree would be listed or removed and pinned under refs/fyr/worktrees/.
	tp := &Temps{
		Now:     func() time.Time { return time.Now().Add(48 * time.Hour) },
		Repos:   func() []string { return []string{repo} },
		Cwds:    func() []string { return nil },
		Auto:    true,
		NoFetch: true,
	}
	tp.SweepWorktrees()

	if view := tp.View(); len(view) != 0 {
		t.Fatalf("SweepWorktrees must never list _try-* worktrees, got %+v", view)
	}
	if _, err := os.Stat(res.WorktreePath); err != nil {
		t.Fatalf("SweepWorktrees must never remove _try-* worktrees: %v", err)
	}
	refs, err := exec.Command("git", "-C", repo, "for-each-ref", "refs/fyr/worktrees/").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(refs)) != "" {
		t.Fatalf("SweepWorktrees must never pin _try-* worktrees, got refs: %s", refs)
	}
}
