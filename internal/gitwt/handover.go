package gitwt

import (
	"context"
	"fmt"
	"github.com/meros/fyr/internal/core"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/meros/fyr/internal/gitdiff"
)

// Trans-host handover's git side (decision 0039, V0.trans-host-handover).

// ReadHandover reads the checkout's git summary for cross-host handover, or
// nil when dir is not inside a git repo.
func ReadHandover(dir string) *core.HandoverGit {
	if dir == "" {
		return nil
	}
	g := Facts(dir)
	if g.Branch == "" {
		return nil
	}
	hg := &core.HandoverGit{
		Repo:     g.Repo,
		Branch:   g.Branch,
		Default:  g.Default,
		Head:     g.Head,
		Ahead:    g.Ahead,
		Unpushed: g.Unpushed,
		Dirty:    g.Dirty,
	}
	if g.Path != "" {
		if fi, err := os.Lstat(filepath.Join(g.Path, ".git")); err == nil && fi.Mode().IsRegular() {
			hg.Worktree = true
		}
	}
	return hg
}

// PrepareTargetWorktree creates or reuses a worktree for git.Branch inside
// targetDir when targetDir is a checkout of the same repo and the branch
// exists locally or on origin. It never fails the handover: if the branch is
// unpushed or missing, it stays in targetDir and returns an explanatory note.
func PrepareTargetWorktree(ctx context.Context, targetDir string, g *core.HandoverGit) (actualDir, note string) {
	if g == nil || g.Branch == "" || (g.Default != "" && g.Branch == g.Default) {
		return targetDir, ""
	}
	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	git := func(args ...string) (string, bool) {
		out, err := gitdiff.Output(tctx, targetDir, args...)
		return strings.TrimSpace(out), err == nil
	}
	top, ok := git("rev-parse", "--show-toplevel")
	if !ok || top == "" {
		return targetDir, ""
	}
	if g.Repo != "" {
		if u, ok := git("remote", "get-url", "origin"); ok && u != "" {
			if NormalizeRemote(u) != g.Repo {
				return targetDir, ""
			}
		}
	}
	from := ""
	if _, ok := git("rev-parse", "--verify", "--quiet", "refs/heads/"+g.Branch); !ok {
		// Best-effort fetch of the branch from origin.
		_, _ = runGit(tctx, targetDir, "fetch", "--no-tags", "origin", g.Branch)
		if _, ok := git("rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+g.Branch); ok {
			from = "origin/" + g.Branch
		} else {
			return targetDir, fmt.Sprintf("Branch %s was not found on origin, so the thread stayed in %s", g.Branch, targetDir)
		}
	}
	ws, err := MakeWorktree(tctx, WorktreeReq{Dir: targetDir, Branch: g.Branch, From: from})
	if err != nil {
		return targetDir, fmt.Sprintf("Could not prepare worktree for %s (%v), so the thread stayed in %s", g.Branch, err, targetDir)
	}
	return ws.Path, fmt.Sprintf("Checked out branch %s in worktree %s", g.Branch, ws.Path)
}
