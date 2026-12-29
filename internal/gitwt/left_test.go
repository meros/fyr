package gitwt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/meros/fyr/internal/core"
)

// what a branch that is still there holds (V0.settled-open-changes): nothing
// beyond its base, commits, changed files in a worktree of it or in the
// change's own worktree off the branch. What git cannot read is not known,
// and never reads as empty.
func TestGitLeft(t *testing.T) {
	work, run := gitRepo(t)
	var g Git
	write := func(d, name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	left := func(wt, branch string) core.BranchLeft {
		t.Helper()
		l, ok := g.Left(work, wt, branch, "origin/HEAD")
		if !ok {
			t.Fatalf("%s: not known", branch)
		}
		return l
	}

	// Never committed on, its worktree gone, and the base moved on.
	run(work, "branch", "bare")
	run(work, "commit", "-q", "--allow-empty", "-m", "base moves on")
	run(work, "push", "-q", "origin", "main")
	if l := left(filepath.Join(t.TempDir(), "gone"), "bare"); !l.Empty() {
		t.Fatalf("a branch never committed on: %+v", l)
	}

	// Its worktree holds a file git does not know yet.
	wt := filepath.Join(t.TempDir(), "wt")
	run(work, "worktree", "add", "-q", wt, "bare")
	if l := left(wt, "bare"); !l.Empty() {
		t.Fatalf("a clean worktree: %+v", l)
	}
	write(wt, "new.txt")
	if l := left(wt, "bare"); l.Empty() || l.Dirty != 1 {
		t.Fatalf("an uncommitted file: %+v", l)
	}
	// Another worktree of the branch than the one the change names counts too.
	if l := left("", "bare"); l.Dirty != 1 {
		t.Fatalf("an uncommitted file in a worktree the change does not name: %+v", l)
	}

	// The worktree left its branch: the file is still nowhere else, and so is
	// a commit made there on no branch.
	run(wt, "checkout", "-q", "--detach")
	if l := left(wt, "bare"); l.Empty() || l.Dirty != 1 {
		t.Fatalf("an uncommitted file off the branch: %+v", l)
	}
	run(wt, "add", "new.txt")
	run(wt, "commit", "-q", "-m", "on no branch")
	if l := left(wt, "bare"); l.Empty() || l.Stray != 1 || l.Dirty != 0 {
		t.Fatalf("a commit on no branch: %+v", l)
	}

	// A worktree whose folder was deleted holds nothing.
	run(work, "branch", "wiped")
	wiped := filepath.Join(t.TempDir(), "wiped")
	run(work, "worktree", "add", "-q", wiped, "wiped")
	os.RemoveAll(wiped)
	if l := left(wiped, "wiped"); !l.Empty() {
		t.Fatalf("a deleted worktree folder: %+v", l)
	}

	// Commits, not pushed and pushed.
	run(work, "checkout", "-q", "-b", "feat2")
	write(work, "a.txt")
	run(work, "add", "a.txt")
	run(work, "commit", "-q", "-m", "a")
	if l := left("", "feat2"); l.Empty() || l.Ahead != 1 || l.Unpushed != 1 || len(l.Tip) != 40 {
		t.Fatalf("one commit: %+v", l)
	}
	run(work, "push", "-q", "-u", "origin", "feat2")
	if l := left("", "feat2"); l.Empty() || l.Ahead != 1 || l.Unpushed != 0 {
		t.Fatalf("pushed: %+v", l)
	}
	// The work is on origin's copy of the branch only.
	run(work, "checkout", "-q", "main")
	run(work, "branch", "-f", "feat2", "origin/main")
	if l := left("", "feat2"); l.Empty() {
		t.Fatalf("the remote branch holds work: %+v", l)
	}

	// The change's folder is the main checkout, on another branch: its files
	// are not this change's.
	write(work, "other.txt")
	if l := left(work, "wiped"); !l.Empty() {
		t.Fatalf("changed files of the main checkout on main: %+v", l)
	}

	if _, ok := g.Left(work, "", "bare", "origin/nosuch"); ok {
		t.Fatal("a base git cannot read is known")
	}
	if _, ok := g.Left(work, "", "nosuch", "origin/HEAD"); ok {
		t.Fatal("a branch that is gone is known")
	}
	if _, ok := g.Left(t.TempDir(), "", "bare", ""); ok {
		t.Fatal("a folder outside git is known")
	}
}
