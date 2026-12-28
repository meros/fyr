package engine

// The git adapter's engine side (decision 0053): reading checkouts, making
// a change's worktree, preparing one for a handover, naming a remote and
// reading a file of origin/main (the merge train's gate). Only this file and
// deps.go import gitwt (TestAdaptersStayBehindTheirSeams).

import (
	"bytes"
	"context"
	"fmt"

	"github.com/meros/fyr/internal/core"
	gitcmd "github.com/meros/fyr/internal/git"
	"github.com/meros/fyr/internal/gitwt"
)

// originRepo is the host/owner/name of the origin of the clone at folder
// when its origin/main holds path, else "".
func originRepo(ctx context.Context, folder, path string) string {
	if _, err := gitcmd.Run(ctx, folder, gitcmd.Opts{}, "cat-file", "-e", "origin/main:"+path); err != nil {
		return ""
	}
	out, err := gitcmd.Run(ctx, folder, gitcmd.Opts{}, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return normalizeRemote(out)
}

// fetchOriginMain fetches origin's main into the clone at dir.
func fetchOriginMain(ctx context.Context, dir string) error {
	if out, err := gitcmd.Cmd(ctx, dir, gitcmd.Opts{}, "fetch", "-q", "origin", "main").CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// originMainFile is path as it is on the clone's origin/main.
func originMainFile(ctx context.Context, dir, path string) ([]byte, error) {
	cmd := gitcmd.Cmd(ctx, dir, gitcmd.Opts{}, "show", "origin/main:"+path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	body, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return body, nil
}

// defaultGitReader reads checkouts with git.
func defaultGitReader() GitReader { return gitwt.Git{} }

// normalizeRemote is a git remote URL as host/owner/name.
func normalizeRemote(u string) string { return gitwt.NormalizeRemote(u) }

// makeWorktree makes a worktree of the repo at dir on branch (from the
// branch from, when given), optionally namespaced and guarded against
// colliding with another active thread's checkout (V0.multi-repo-hygiene).
func makeWorktree(ctx context.Context, dir, branch, from, namespace string, ownedByOther func(string) bool) (core.Workspace, error) {
	return gitwt.MakeWorktree(ctx, gitwt.WorktreeReq{
		Dir:          dir,
		Branch:       branch,
		From:         from,
		Namespace:    namespace,
		OwnedByOther: ownedByOther,
	})
}

// hookRunning says the repo's post-checkout hook still runs in the worktree
// at path.
func hookRunning(path string) bool { return gitwt.HookRunning(path) }

// prepareTargetWorktree prepares the folder a handed-over thread works in.
func prepareTargetWorktree(ctx context.Context, dir string, g *core.HandoverGit) (string, string) {
	return gitwt.PrepareTargetWorktree(ctx, dir, g)
}

// isTryWorktree reports whether path is an ephemeral _try-* worktree (decision 0054).
func isTryWorktree(path string) bool { return gitwt.IsTryWorktree(path) }

// tryWorktreeShort returns the short folder suffix for wsID.
func tryWorktreeShort(wsID string) string { return gitwt.TryWorktreeShort(wsID) }

// tryWorktreePath returns <main>/.claude/worktrees/_try-<ws-short>.
func tryWorktreePath(main, wsID string) string { return gitwt.TryWorktreePath(main, wsID) }

// repoHeadSHA returns the full HEAD SHA of dir, or "" if not a git repo.
func repoHeadSHA(ctx context.Context, dir string) string { return gitwt.RepoHeadSHA(ctx, dir) }

type (
	tryBranch         = gitwt.TryBranch
	tryAssembleReq    = gitwt.TryAssembleReq
	tryAssembleResult = gitwt.TryAssembleResult
	tryDirtyError     = gitwt.TryDirtyError
	tryConflictError  = gitwt.TryConflictError
)

func assembleTry(ctx context.Context, req tryAssembleReq) (tryAssembleResult, error) {
	return gitwt.AssembleTry(ctx, req)
}

func removeTryWorktree(ctx context.Context, repoDir, wsID string) error {
	return gitwt.RemoveTryWorktree(ctx, repoDir, wsID)
}

func pruneOrphanTryWorktrees(ctx context.Context, repoDirs []string, activeShortIDs map[string]bool, busyPath func(path string) bool) []string {
	return gitwt.PruneOrphanTryWorktrees(ctx, repoDirs, activeShortIDs, busyPath)
}
