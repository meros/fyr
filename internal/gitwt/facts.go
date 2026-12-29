package gitwt

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/git"
)

// The git observer (#35): branch facts of a checkout.

// callBudget bounds one git call of Facts and End.
var callBudget = 3 * time.Second

// runner runs git in dir for Facts and End. Each call has its own budget: one budget for all ten calls of Facts ran out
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

// Facts reads the branch facts of a checkout after a run: branch, base, commits ahead of the base, unpushed commits and
// changed files. Outside git, or on a timeout, only what was read is set.
func Facts(dir string) core.GitFacts {
	if IsTryWorktree(dir) {
		return core.GitFacts{}
	}
	git, _ := runner(dir)
	var g core.GitFacts
	g.Branch, _ = git("branch", "--show-current")
	if g.Branch == "" {
		return g
	}
	g.Path, _ = git("rev-parse", "--show-toplevel")
	if IsTryWorktree(g.Path) {
		return core.GitFacts{}
	}
	origin := false
	if u, ok := git("remote", "get-url", "origin"); ok {
		g.Repo, origin = NormalizeRemote(u), true
	} else {
		// a repo with no remote is named by its main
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
				g.Default = b // its local main is the default branch
			}
			break
		}
	}
	if n, ok := git("rev-list", "--count", "@{upstream}..HEAD"); ok {
		g.Unpushed, _ = strconv.Atoi(n)
	} else if origin {
		g.Unpushed = g.Ahead // no upstream: nothing of the branch is pushed
	} // with no remote there is nowhere to push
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
// stands in (ownHead); a branch with no such commit is never merged by
// ancestry.
//
// Work also lands without its commits (V0.landed-by-proof): a branch still
// there whose every commit is on base by its content (git cherry: a rebase or
// a cherry-pick) and that no worktree holds with uncommitted changes is
// merged; a branch that is gone is merged when the default branch's reflog
// says it was merged in after since and base holds that merge. A branch gone
// with neither proof is gone, not merged. known is false
// when dir is not a git checkout, or git hangs before the branch is read.
func (Git) End(dir, branch, base, lastHead string, since time.Time) (gone, merged, known bool) {
	git, hung := runner(dir)
	if _, ok := git("rev-parse", "--git-dir"); !ok {
		return false, false, false
	}
	tip, _ := git("rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if hung() {
		return false, false, false // a timeout is no answer: the branch is not known to be gone
	}
	gone = tip == ""
	// a repo with no remote lands on its local
	// main; "HEAD" is the base change_open stores there.
	_, origin := git("remote", "get-url", "origin")
	bases := []string{base}
	if base == "" || base == "HEAD" {
		bases = baseCandidates(origin)
	}
	// #51, a branch behind its base has nothing of its own to
	// merge, so its tip's ancestor test answers true for every base that
	// moved on. The test is on the head Fyr saw ahead of the base instead.
	// when Fyr never saw one (the work was
	// committed and merged within one run), the branch's reflog stands in
	// for it: the newest commit made on the branch.
	if lastHead == "" && !gone {
		lastHead = ownHead(git, branch)
	}
	if lastHead != "" {
		for _, b := range bases {
			if b == branch {
				continue // the base itself is no change of its own
			}
			// a branch merged without a PR and left in
			// place is level with its base, or behind it. Commits on it that are not
			// on the base are work of its own still to land.
			if !gone {
				if n, ok := git("rev-list", "--count", b+".."+branch); !ok || n != "0" {
					continue
				}
			}
			if _, ok := git("merge-base", "--is-ancestor", lastHead, b); ok {
				return gone, true, true
			}
		}
	}
	if gone {
		return true, mergedByReflog(git, branch, bases, origin, since), true
	}
	return false, landedByContent(git, branch, bases), true
}

// landedByContent reports a branch whose commits are all on a base by their
// content (git cherry marks each "-"), none of them empty (an empty commit
// matches every other), and that no worktree holds with uncommitted
// changes.
func landedByContent(git func(args ...string) (string, bool), branch string, bases []string) bool {
	for _, b := range bases {
		if b == branch {
			continue
		}
		out, ok := git("cherry", b, branch)
		if !ok || out == "" {
			continue
		}
		all := true
		for _, l := range strings.Split(out, "\n") {
			all = all && strings.HasPrefix(l, "- ")
		}
		if !all {
			return false // work of its own not on this base
		}
		n, ok1 := git("rev-list", "--count", "--no-merges", b+".."+branch)
		m, ok2 := git("rev-list", "--count", "--no-merges", b+".."+branch, "--", ".")
		if !ok1 || !ok2 || n != m || n == "0" {
			return false // an empty commit proves nothing
		}
		return !dirtyWorktree(git, branch)
	}
	return false
}

// dirtyWorktree reports a worktree of the repo that has branch checked out
// with uncommitted changes, or one git could not read.
func dirtyWorktree(git func(args ...string) (string, bool), branch string) bool {
	n, _, ok := changedFiles(git, branch)
	return !ok || n > 0
}

// changedFiles counts the changed files of the worktrees that have branch
// checked out, and names those worktrees. One whose folder is gone
// ("prunable") holds nothing. ok is false when git could not read one.
func changedFiles(git func(args ...string) (string, bool), branch string) (n int, paths []string, ok bool) {
	out, ok := git("worktree", "list", "--porcelain")
	if !ok {
		return 0, nil, false
	}
	for _, block := range strings.Split(out, "\n\n") {
		path, on, gone := "", false, false
		for _, l := range strings.Split(block, "\n") {
			if p, ok := strings.CutPrefix(l, "worktree "); ok {
				path = p
			}
			on = on || l == "branch refs/heads/"+branch
			gone = gone || l == "prunable" || strings.HasPrefix(l, "prunable ")
		}
		if !on || gone || path == "" {
			continue
		}
		wt, _ := runner(path)
		m, ok := statusLines(wt)
		if !ok {
			return 0, nil, false
		}
		n += m
		paths = append(paths, path)
	}
	return n, paths, true
}

// statusLines counts what git status lists: the changed files, new ones too.
func statusLines(git func(args ...string) (string, bool)) (int, bool) {
	st, ok := git("status", "--porcelain")
	if !ok || st == "" {
		return 0, ok
	}
	return len(strings.Split(st, "\n")), true
}

// Left reads what branch, which End found neither gone nor merged, still
// holds (V0.settled-open-changes), in the checkout at dir. worktree is the
// change's own folder, "" for none: when it left the branch, its changed
// files and its commits on no branch are still work that is nowhere else.
// The main checkout's files on another branch are not the change's. known is
// false when git cannot say: a branch is never taken as empty then.
func (Git) Left(dir, worktree, branch, base string) (l core.BranchLeft, known bool) {
	git, _ := runner(dir)
	tip, ok := git("rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if !ok || tip == "" {
		return l, false
	}
	l.Tip = tip
	_, origin := git("remote", "get-url", "origin")
	bases := []string{base}
	if base == "" || base == "HEAD" {
		bases = baseCandidates(origin)
	}
	count := func(from, to string) (int, bool) {
		out, ok := git("rev-list", "--count", from+".."+to)
		n, err := strconv.Atoi(out)
		return n, ok && err == nil
	}
	on := ""
	for _, b := range bases {
		if b == branch {
			continue // the base itself is no change of its own
		}
		if n, ok := count(b, branch); ok {
			on, l.Ahead = b, n
			break
		}
	}
	if on == "" {
		return l, false
	}
	if origin {
		l.Unpushed = l.Ahead
		for _, up := range []string{branch + "@{upstream}", "refs/remotes/origin/" + branch} {
			if _, ok := git("rev-parse", "--verify", "--quiet", up); !ok {
				continue
			}
			n, ok := count(up, branch)
			if !ok {
				return l, false
			}
			l.Unpushed = min(n, l.Unpushed)
			// Work pushed to the branch from elsewhere is work of the branch.
			if m, ok := count(on, up); ok {
				l.Ahead = max(l.Ahead, m)
			}
		}
	}
	var paths []string
	if l.Dirty, paths, ok = changedFiles(git, branch); !ok {
		return l, false
	}
	if worktree == "" {
		return l, true
	}
	wt, hung := runner(worktree)
	top, ok := wt("rev-parse", "--path-format=absolute", "--show-toplevel")
	if !ok {
		return l, !hung() // removed: it holds nothing
	}
	if slices.Contains(paths, top) || top == mainCheckout(git, "") {
		return l, true
	}
	n, ok := statusLines(wt)
	if !ok {
		return l, false
	}
	l.Dirty += n
	out, ok := wt("rev-list", "--count", "HEAD", "--not", "--branches", "--remotes")
	if l.Stray, _ = strconv.Atoi(out); !ok {
		return l, false
	}
	return l, true
}

// mergedByReflog reports a gone branch that the default branch's reflog says
// was merged in ("merge <branch>: ...", by git merge or git pull) after
// since, where a base holds that merge: proof that the work landed without a
// branch left to read.
func mergedByReflog(git func(args ...string) (string, bool), branch string, bases []string, origin bool, since time.Time) bool {
	var locals []string
	if d, ok := git("symbolic-ref", "--short", "refs/remotes/origin/HEAD"); ok {
		locals = append(locals, strings.TrimPrefix(d, "origin/"))
	}
	for _, b := range append(baseCandidates(false), bases...) {
		b = strings.TrimPrefix(b, "origin/")
		if b != "HEAD" && b != "" && !slices.Contains(locals, b) {
			locals = append(locals, b)
		}
	}
	for _, l := range locals {
		if l == branch {
			continue
		}
		out, ok := git("log", "-g", "--date=unix", "--format=%H%x09%gd%x09%gs", "refs/heads/"+l, "--")
		if !ok {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			subj := parts[2]
			if !strings.HasPrefix(subj, "merge "+branch+":") && !strings.HasPrefix(subj, "merge origin/"+branch+":") {
				continue
			}
			if at, ok := reflogTime(parts[1]); !ok || at.Before(since) {
				continue
			}
			for _, b := range bases {
				if _, ok := git("merge-base", "--is-ancestor", parts[0], b); ok {
					return true
				}
			}
		}
	}
	return false
}

// reflogTime reads the time of a reflog selector printed with --date=unix
// ("main@{1766900000}").
func reflogTime(sel string) (time.Time, bool) {
	i, j := strings.LastIndex(sel, "@{"), strings.LastIndex(sel, "}")
	if i < 0 || j < i {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(sel[i+2:j], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(n, 0), true
}

// ownHead is the newest commit made on branch, read from its reflog, or "" when git shows none. Only a commit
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
// branch, and in a repo with no remote its local main or master.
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
