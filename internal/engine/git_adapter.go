package engine

// The git adapter's engine side (decision 0053): reading checkouts, making
// a change's worktree, preparing one for a handover and naming a remote.
// Only this file and deps.go import gitwt (TestAdaptersStayBehindTheirSeams).

import (
	"context"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/gitwt"
)

// defaultGitReader reads checkouts with git.
func defaultGitReader() GitReader { return gitwt.Git{} }

// normalizeRemote is a git remote URL as host/owner/name.
func normalizeRemote(u string) string { return gitwt.NormalizeRemote(u) }

// makeWorktree makes a worktree of the repo at dir on branch (from the
// branch from, when given).
func makeWorktree(ctx context.Context, dir, branch, from string) (core.Workspace, error) {
	return gitwt.MakeWorktree(ctx, gitwt.WorktreeReq{Dir: dir, Branch: branch, From: from})
}

// hookRunning says the repo's post-checkout hook still runs in the worktree
// at path (V0.worktree-slow-hook).
func hookRunning(path string) bool { return gitwt.HookRunning(path) }

// prepareTargetWorktree prepares the folder a handed-over thread works in.
func prepareTargetWorktree(ctx context.Context, dir string, g *core.HandoverGit) (string, string) {
	return gitwt.PrepareTargetWorktree(ctx, dir, g)
}
