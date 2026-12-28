package gitwt

// change_open {workspace: true} makes a worktree of one
// repo on the change's branch (decision 0019), so two changes never share a
// working tree.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/fsutil"
	"github.com/meros/fyr/internal/git"
)

// WorktreeDir is where Fyr puts the worktrees it makes, under the main
// checkout of the repo.
const WorktreeDir = ".claude/worktrees"

// WorktreeReq asks for a worktree of the repo at Dir on Branch. From is the
// branch to start a new branch from (the change it builds on); "" starts it
// from the repo's default branch on origin. Namespace optionally prefixes the
// worktree folder name ("<namespace>-<branchSlug>") so parallel goals do not
// share a path. OwnedByOther, when set, refuses silent reuse of an existing
// worktree owned by another active thread (V0.multi-repo-hygiene).
type WorktreeReq struct {
	Dir, Branch, From string
	Namespace         string
	OwnedByOther      func(path string) bool
}

var unsafeSlug = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// worktreeName is a folder name for branch, optionally prefixed with ns:
// "feat/x" is "feat-x"; with ns "a1b2c3d4" it is "a1b2c3d4-feat-x".
func worktreeName(ns, branch string) string {
	s := strings.Trim(unsafeSlug.ReplaceAllString(strings.ReplaceAll(branch, "/", "-"), "-"), "-.")
	if s == "" {
		s = "change"
	}
	ns = strings.Trim(unsafeSlug.ReplaceAllString(strings.ReplaceAll(ns, "/", "-"), "-"), "-.")
	if ns != "" {
		return ns + "-" + s
	}
	return s
}

// MakeWorktree gives the change a worktree of the repo at r.Dir on
// r.Branch. When the branch is already checked out in a worktree, that one
// is returned and Fyr did not make it (MadeByFyr false), unless OwnedByOther
// reports it is owned by another active thread (in which case MakeWorktree
// returns an error instead of handing two agents the same directory).
// Otherwise a new worktree goes at <main checkout>/.claude/worktrees/<name>:
// on the branch when it exists, else on a new branch from r.From or origin's
// default branch, with no upstream so a plain push never goes to the base.
//
// it returns once the checkout is there, also while the
// repo's post-checkout hook still runs (HookRunning), and a call that gave up
// before that is picked up by the next one for the branch.
func MakeWorktree(ctx context.Context, r WorktreeReq) (core.Workspace, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	branch := strings.TrimSpace(r.Branch)
	if branch == "" {
		return core.Workspace{}, errors.New("a worktree needs a branch")
	}
	run := func(dir string, args ...string) (string, error) { return runGit(ctx, dir, args...) }
	if _, err := run(r.Dir, "check-ref-format", "--branch", branch); err != nil {
		return core.Workspace{}, fmt.Errorf("%q is not a valid branch name", branch)
	}
	common, err := run(r.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return core.Workspace{}, fmt.Errorf("%s is not in a git repo; pass repo: the folder of the repo this change is in", r.Dir)
	}
	if filepath.Base(common) != ".git" {
		return core.Workspace{}, fmt.Errorf("%s is a bare repo; pass repo: a checkout of it", r.Dir)
	}
	main := filepath.Dir(common)
	ws := core.Workspace{Repo: main, Branch: branch}
	if u, err := run(main, "remote", "get-url", "origin"); err == nil && u != "" {
		ws.Repo = NormalizeRemote(u)
	}
	path := filepath.Join(main, WorktreeDir, worktreeName(r.Namespace, branch))
	if a := unclaimed(path, branch); a != nil {
		return a.wait(ctx)
	}
	if existing := checkedOut(ctx, main, branch); existing != "" {
		if r.OwnedByOther != nil && r.OwnedByOther(existing) {
			return core.Workspace{}, fmt.Errorf("branch %q is already checked out by another thread; use a distinct branch name", branch)
		}
		ws.Path = existing
		return ws, nil
	}
	if _, err := os.Stat(path); err == nil {
		return core.Workspace{}, fmt.Errorf("%s already exists and is not a worktree on %s; pick another branch", path, branch)
	}
	if err := exclude(common); err != nil { // only keeps git status clean; not worth failing the worktree
		log.Printf("gitwt: %s not excluded from git status: %v", WorktreeDir, err)
	}
	if _, err := run(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		ws.Path, ws.MadeByFyr, ws.Base = path, true, r.From
		return startAdd(ctx, main, ws, path, branch).wait(ctx)
	}
	from := r.From
	if from != "" {
		if _, err := run(main, "rev-parse", "--verify", "--quiet", from+"^{commit}"); err != nil {
			return core.Workspace{}, fmt.Errorf("the change this one builds on is on %s, which this repo does not have", from)
		}
	} else {
		from = defaultBase(ctx, main)
	}
	ws.Path, ws.MadeByFyr, ws.Base = path, true, from
	return startAdd(ctx, main, ws, "--no-track", "-b", branch, path, from).wait(ctx)
}

// checkedOut is the worktree of main's repo that has branch checked out,
// or "".
func checkedOut(ctx context.Context, main, branch string) string {
	out, err := runGit(ctx, main, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	for _, w := range git.ParseWorktrees(out) {
		if w.Branch == branch {
			return w.Path
		}
	}
	return ""
}

// defaultBase fetches origin and returns its default branch (origin/HEAD,
// else origin/main or origin/master), or HEAD for a repo with no origin.
// A failed fetch starts from what was fetched last.
func defaultBase(ctx context.Context, main string) string {
	if _, err := runGit(ctx, main, "remote", "get-url", "origin"); err != nil {
		return "HEAD"
	}
	fctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	runGit(fctx, main, "fetch", "--quiet", "origin")
	cancel()
	if d, err := runGit(ctx, main, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && d != "" {
		return d
	}
	for _, b := range []string{"origin/main", "origin/master"} {
		if _, err := runGit(ctx, main, "rev-parse", "--verify", "--quiet", b); err == nil {
			return b
		}
	}
	return "HEAD"
}

// exclude keeps Fyr's worktrees out of the main checkout's git status: it
// adds the folder to the repo's info/exclude once.
func exclude(common string) error {
	f := filepath.Join(common, "info", "exclude")
	b, err := os.ReadFile(f)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l == "/"+WorktreeDir+"/" || l == "**/"+WorktreeDir+"/" || l == WorktreeDir+"/" {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	s := string(b)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return fsutil.WriteAtomic(f, []byte(s+"/"+WorktreeDir+"/\n"), 0o644)
}

// runGit runs git in dir with no prompt and returns its trimmed stdout; an
// error carries git's own line.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return git.Run(ctx, dir, git.Opts{}, args...)
}
