package gitwt

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/git"
)

// The git observer (#35): branch facts of a checkout.

// callBudget bounds one git call of Facts and End.
var callBudget = 3 * time.Second

// runner runs git in dir for Facts and End. Each call has its own budget
// (V0.gitfacts-budget-flake): one budget for all ten calls of Facts ran out
// on a busy host, where each start of git is slow, and left Head and Base
// empty in a checkout that has both (End then read a live branch as gone).
// A call that runs out means git hangs (a lock, a dead mount): every call
// after it fails at once, so a hung checkout still costs one budget.
// git.Output turns optional locks off, so `git status` never takes
// the index lock while the agent runs git (review 2026-11-15).
func runner(dir string) (run func(args ...string) (string, bool), hung func() bool) {
	stuck := false
	hung = func() bool { return stuck }
	run = func(args ...string) (string, bool) {
		if stuck {
			return "", false
		}
		ctx, cancel := context.WithTimeout(context.Background(), callBudget)
		defer cancel()
		out, err := git.Output(ctx, dir, args...)
		if ctx.Err() != nil {
			stuck = true
			return "", false
		}
		return strings.TrimSpace(out), err == nil
	}
	return run, hung
}

// Facts reads the branch facts of a checkout after a run (SPEC 0.5 V0.2,
// V0.59 (3)): branch, base, commits ahead of the base, unpushed commits and
// changed files. Outside git, or on a timeout, only what was read is set.
func Facts(dir string) core.GitFacts {
	git, _ := runner(dir)
	var g core.GitFacts
	g.Branch, _ = git("branch", "--show-current")
	if g.Branch == "" {
		return g
	}
	g.Path, _ = git("rev-parse", "--show-toplevel")
	origin := false
	if u, ok := git("remote", "get-url", "origin"); ok {
		g.Repo, origin = NormalizeRemote(u), true
	} else {
		// V0.local-repo-landed: a repo with no remote is named by its main
		// checkout, the same in each of its worktrees (MakeWorktree names it
		// so too), not by the worktree the run is in.
		g.Repo = mainCheckout(git, g.Path)
	}
	g.Head, _ = git("rev-parse", "--short", "HEAD")
	if d, ok := git("symbolic-ref", "--short", "refs/remotes/origin/HEAD"); ok {
		g.Default = strings.TrimPrefix(d, "origin/")
	}
	for _, b := range baseCandidates(origin) {
		if mb, ok := git("merge-base", b, "HEAD"); ok && mb != "" {
			g.Base = b
			if n, ok := git("rev-list", "--count", mb+"..HEAD"); ok {
				g.Ahead, _ = strconv.Atoi(n)
			}
			g.BaseHead, _ = git("rev-parse", "--short", b)
			if !origin {
				g.Default = b // V0.local-repo-landed: its local main is the default branch
			}
			break
		}
	}
	if n, ok := git("rev-list", "--count", "@{upstream}..HEAD"); ok {
		g.Unpushed, _ = strconv.Atoi(n)
	} else if origin {
		g.Unpushed = g.Ahead // no upstream: nothing of the branch is pushed
	} // V0.local-repo-landed: with no remote there is nowhere to push
	if st, ok := git("status", "--porcelain"); ok && st != "" {
		g.Dirty = len(strings.Split(st, "\n"))
	}
	return g
}

// Git is the host's git observer (#35): the facts of a checkout, and how a
// record's branch ended.
type Git struct{}

// Facts are the branch facts of the checkout at dir.
func (Git) Facts(dir string) core.GitFacts { return Facts(dir) }

// End reads whether branch in the checkout at dir is gone, and whether it
// is merged into base (origin/HEAD, origin/main or origin/master when base
// is ""). lastHead is the newest head Fyr saw ahead of the base: the branch
// is merged when lastHead is an ancestor of base and the branch, when it is
// still there, has no commit of its own that is not on base. With no
// lastHead, the newest commit made on the branch as its reflog shows it
// stands in (ownHead); a branch with no such commit is never merged. known is false
// when dir is not a git checkout, or git hangs before the branch is read.
func (Git) End(dir, branch, base, lastHead string) (gone, merged, known bool) {
	git, hung := runner(dir)
	if _, ok := git("rev-parse", "--git-dir"); !ok {
		return false, false, false
	}
	tip, _ := git("rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if hung() {
		return false, false, false // a timeout is no answer: the branch is not known to be gone
	}
	gone = tip == ""
	// #51, V0.76 (1): a branch behind its base has nothing of its own to
	// merge, so its tip's ancestor test answers true for every base that
	// moved on. The test is on the head Fyr saw ahead of the base instead.
	// V0.branch-landed-no-head (1): when Fyr never saw one (the work was
	// committed and merged within one run), the branch's reflog stands in
	// for it: the newest commit made on the branch.
	if lastHead == "" && !gone {
		lastHead = ownHead(git, branch)
	}
	if lastHead == "" {
		return gone, false, true
	}
	// V0.local-merge-landed (1): a branch merged without a PR and left in
	// place is level with its base, or behind it. Commits on it that are not
	// on the base are work of its own still to land.
	bases := []string{base}
	if base == "" || base == "HEAD" {
		// V0.local-repo-landed: a repo with no remote lands on its local
		// main; "HEAD" is the base change_open stores there.
		_, origin := git("remote", "get-url", "origin")
		bases = baseCandidates(origin)
	}
	for _, b := range bases {
		if b == branch {
			continue // the base itself is no change of its own
		}
		if !gone {
			if n, ok := git("rev-list", "--count", b+".."+branch); !ok || n != "0" {
				continue
			}
		}
		if _, ok := git("merge-base", "--is-ancestor", lastHead, b); ok {
			return gone, true, true
		}
	}
	return gone, false, true
}

// ownHead is the newest commit made on branch, read from its reflog
// (V0.branch-landed-no-head (1)), or "" when git shows none. Only a commit
// made on the branch (commit, amend, cherry-pick, revert, am) proves work
// of its own; a branch made at the base, fast-forwarded, reset or rebased
// with no such commit has none, so it never reads as merged. A rebase
// after such a commit moves the work, so its result counts as the newest.
// A reset after it does not: the commit it dropped stays the newest, and
// it is on the base only if it landed.
func ownHead(git func(args ...string) (string, bool), branch string) string {
	out, ok := git("log", "-g", "--format=%H%x09%gs", "refs/heads/"+branch, "--")
	if !ok || out == "" {
		return ""
	}
	made := false
	newest := ""
	for _, line := range strings.Split(out, "\n") { // newest first
		sha, subject, _ := strings.Cut(line, "\t")
		committed := false
		for _, p := range []string{"commit:", "commit (", "cherry-pick:", "revert:", "am:"} {
			committed = committed || strings.HasPrefix(subject, p)
		}
		made = made || committed
		if newest == "" && (committed || strings.HasPrefix(subject, "rebase (finish)") || strings.HasPrefix(subject, "rebase -i (finish)")) {
			newest = sha
		}
	}
	if !made {
		return ""
	}
	return newest
}

// baseCandidates are the bases a branch is read against: origin's default
// branch, and in a repo with no remote its local main or master
// (V0.local-repo-landed).
func baseCandidates(origin bool) []string {
	if origin {
		return []string{"origin/HEAD", "origin/main", "origin/master"}
	}
	return []string{"main", "master"}
}

// mainCheckout is the main checkout of the repo whose checkout is at top:
// the folder of its common .git directory, else top.
func mainCheckout(git func(args ...string) (string, bool), top string) string {
	if c, ok := git("rev-parse", "--path-format=absolute", "--git-common-dir"); ok && filepath.Base(c) == ".git" {
		return filepath.Dir(c)
	}
	return top
}

// NormalizeRemote turns a git remote into host/owner/name: git@github.com:o/r.git
// and https://github.com/o/r are both github.com/o/r.
func NormalizeRemote(u string) string {
	u = strings.TrimSpace(u)
	u = strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
	for _, p := range []string{"https://", "http://", "ssh://", "git://"} {
		u = strings.TrimPrefix(u, p)
	}
	if i := strings.Index(u, "@"); i >= 0 {
		u = u[i+1:]
	}
	if i := strings.Index(u, ":"); i >= 0 && !strings.Contains(u[:i], "/") {
		u = u[:i] + "/" + u[i+1:]
	}
	if i := strings.Index(u, "/"); i > 0 {
		u = strings.ToLower(u[:i]) + u[i:]
	}
	return u
}
