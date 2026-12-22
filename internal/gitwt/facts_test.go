package gitwt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// SPEC 0.5 V0.59 (3): the host reads branch, base, commits ahead, unpushed
// commits and changed files after a run.
func TestGitFacts(t *testing.T) {
	dir := t.TempDir()
	origin := filepath.Join(dir, "origin.git")
	work := filepath.Join(dir, "work")
	run := func(d string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = d
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v %s", args, err, out)
		}
	}
	run(dir, "init", "-q", "--bare", "-b", "main", origin)
	run(dir, "clone", "-q", origin, work)
	run(work, "commit", "-q", "--allow-empty", "-m", "base")
	run(work, "push", "-q", "origin", "main")
	run(work, "checkout", "-q", "-b", "feat")
	run(work, "commit", "-q", "--allow-empty", "-m", "one")
	run(work, "commit", "-q", "--allow-empty", "-m", "two")
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("x"), 0o644)
	g := Facts(work)
	if g.Branch != "feat" || g.Ahead != 2 || g.Unpushed != 2 || g.Dirty != 1 || g.Head == "" || g.Base == "" {
		t.Fatalf("facts before push: %+v", g)
	}
	run(work, "push", "-q", "-u", "origin", "feat")
	if g := Facts(work); g.Unpushed != 0 || g.Ahead != 2 {
		t.Fatalf("after push: %+v", g)
	}
	if g := Facts(dir); g.Branch != "" {
		t.Fatalf("outside git: %+v", g)
	}
}

func TestNormalizeRemote(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:meros/fyr.git":   "github.com/meros/fyr",
		"https://GitHub.com/meros/fyr/":  "github.com/meros/fyr",
		"ssh://git@github.com/meros/fyr": "github.com/meros/fyr",
	} {
		if got := NormalizeRemote(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// review 2026-11-15: Facts reads with optional locks off, as git.Output
// does, so `git status` after a run never takes the index lock while the
// agent runs git itself.
func TestGitFactsNoOptionalLocks(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	sh, err := exec.LookPath("sh") // the nix build sandbox has no /usr/bin/env
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	log := filepath.Join(dir, "env.log")
	os.MkdirAll(bin, 0o755)
	script := "#!" + sh + "\necho \"${GIT_OPTIONAL_LOCKS:-unset} $*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(dir, "work")
	if out, err := exec.Command(real, "init", "-q", "-b", "main", work).CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	Facts(work)
	b, err := os.ReadFile(log)
	if err != nil || len(b) == 0 {
		t.Fatalf("Facts ran no git: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(line, "0 ") {
			t.Errorf("git without GIT_OPTIONAL_LOCKS=0: %s", line)
		}
	}
}

// #35: an observed branch ends when it is merged into its base (its head is
// an ancestor of origin/<base>), or when it is gone without a merge.
func TestGitEnd(t *testing.T) {
	dir := t.TempDir()
	origin := filepath.Join(dir, "origin.git")
	work := filepath.Join(dir, "work")
	git := func(d string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = d
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Skipf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(dir, "init", "-q", "--bare", "-b", "main", origin)
	git(dir, "clone", "-q", origin, work)
	git(work, "commit", "-q", "--allow-empty", "-m", "base")
	git(work, "push", "-q", "origin", "main")
	git(work, "checkout", "-q", "-b", "feat")
	git(work, "commit", "-q", "--allow-empty", "-m", "one")
	head := git(work, "rev-parse", "--short", "HEAD")
	if g := Facts(work); g.Path == "" || g.Head != head {
		t.Fatalf("facts: %+v", g)
	}
	var g Git
	if gone, merged, known := g.End(work, "feat", "origin/main", head); gone || merged || !known {
		t.Fatalf("open branch: gone %v merged %v known %v", gone, merged, known)
	}
	git(work, "checkout", "-q", "-b", "spike")
	git(work, "commit", "-q", "--allow-empty", "-m", "spike")
	spike := git(work, "rev-parse", "--short", "HEAD")
	git(work, "checkout", "-q", "main")
	git(work, "merge", "-q", "--ff-only", "feat")
	git(work, "push", "-q", "origin", "main")
	git(work, "branch", "-q", "-d", "feat")
	git(work, "branch", "-q", "-D", "spike")
	if gone, merged, _ := g.End(work, "feat", "origin/main", head); !gone || !merged {
		t.Fatalf("merged and deleted: gone %v merged %v", gone, merged)
	}
	if gone, merged, _ := g.End(work, "spike", "", spike); !gone || merged {
		t.Fatalf("deleted without a merge: gone %v merged %v", gone, merged)
	}
	// #51, V0.76 (1): a branch behind its base is not merged into it, though its head is an ancestor of it:
	// Fyr saw no commit of its own on it (lastHead "").
	lag := git(work, "rev-parse", "--short", "HEAD")
	git(work, "branch", "-q", "lag", lag)
	git(work, "commit", "-q", "--allow-empty", "-m", "base moves on")
	git(work, "push", "-q", "origin", "main")
	if gone, merged, _ := g.End(work, "lag", "origin/main", ""); gone || merged {
		t.Fatalf("behind the base: gone %v merged %v", gone, merged)
	}
	// V0.local-merge-landed (1): a branch merged into the base without a PR and left in place is merged: the head
	// Fyr saw ahead of the base is on it, and the branch has nothing of its own beside it.
	git(work, "checkout", "-q", "-b", "local")
	git(work, "commit", "-q", "--allow-empty", "-m", "local work")
	local := git(work, "rev-parse", "--short", "HEAD")
	git(work, "checkout", "-q", "main")
	git(work, "merge", "-q", "--no-ff", "-m", "merge local", "local")
	git(work, "push", "-q", "origin", "main")
	if gone, merged, _ := g.End(work, "local", "origin/main", local); gone || !merged {
		t.Fatalf("merged locally and pushed, branch kept: gone %v merged %v", gone, merged)
	}
	// A commit after the merge is work of its own that is not on the base.
	git(work, "checkout", "-q", "local")
	git(work, "commit", "-q", "--allow-empty", "-m", "more")
	if gone, merged, _ := g.End(work, "local", "origin/main", local); gone || merged {
		t.Fatalf("new work after the merge: gone %v merged %v", gone, merged)
	}
	if _, _, known := g.End(dir, "feat", "", head); known {
		t.Fatal("a folder that is not a checkout is known")
	}
}

// V0.gitfacts-budget-flake: a git call that hangs is no answer. End does not
// read a branch it could not look up as gone, and Facts stops at the first
// call that runs out instead of spending a budget on each.
func TestGitHangIsNoAnswer(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	if out, err := exec.Command(real, "init", "-q", "-b", "main", work).CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	// rev-parse --verify (End's branch lookup) and --short (Facts' head) hang.
	script := "#!" + sh + "\ncase \"$*\" in *--verify*|*--short*) exec sleep 5;; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := callBudget
	callBudget = 300 * time.Millisecond
	t.Cleanup(func() { callBudget = old })

	if gone, merged, known := (Git{}).End(work, "feat", "", "abc123"); gone || merged || known {
		t.Fatalf("hung lookup: gone %v merged %v known %v", gone, merged, known)
	}
	start := time.Now()
	g := Facts(work)
	if g.Branch != "main" || g.Head != "" {
		t.Fatalf("facts: %+v", g)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Facts kept calling a hung git: %v", d)
	}
}

// V0.branch-landed-no-head (1): with no head Fyr saw ahead of the base, a
// branch that has commits made on it and whose work is on the base is
// merged; a branch made at the base and never committed on is not, however
// it was moved there.
func TestGitEndNoRecordedHead(t *testing.T) {
	work, run := gitRepo(t)
	var g Git
	merged := func(branch string) bool {
		t.Helper()
		gone, m, known := g.End(work, branch, "origin/HEAD", "")
		if gone || !known {
			t.Fatalf("%s: gone %v known %v", branch, gone, known)
		}
		return m
	}
	// Made at the base and never committed on: level with it, then behind it, then fast-forwarded and rebased onto it.
	run(work, "branch", "idle")
	run(work, "branch", "ff")
	run(work, "branch", "rebased")
	if merged("idle") {
		t.Fatal("a branch made at the base reads as merged")
	}
	run(work, "commit", "-q", "--allow-empty", "-m", "base moves on")
	run(work, "push", "-q", "origin", "main")
	run(work, "checkout", "-q", "ff")
	run(work, "merge", "-q", "--ff-only", "origin/main")
	run(work, "checkout", "-q", "rebased")
	run(work, "rebase", "-q", "origin/main")
	run(work, "checkout", "-q", "main")
	for _, b := range []string{"idle", "ff", "rebased"} {
		if merged(b) {
			t.Fatalf("%s: a branch never committed on reads as merged", b)
		}
	}
	// Committed on in its own worktree, rebased, fast-forwarded into main and pushed; the worktree removed, the branch kept.
	wt := filepath.Join(t.TempDir(), "wt")
	run(work, "worktree", "add", "-q", "-b", "done", wt, "origin/main")
	run(wt, "commit", "-q", "--allow-empty", "-m", "wip")
	run(wt, "commit", "-q", "--amend", "--allow-empty", "-m", "the work")
	run(work, "commit", "-q", "--allow-empty", "-m", "base moves on again")
	run(work, "push", "-q", "origin", "main")
	run(wt, "rebase", "-q", "origin/main")
	if merged("done") {
		t.Fatal("committed work not on the base reads as merged")
	}
	run(work, "merge", "-q", "--ff-only", "done")
	run(work, "push", "-q", "origin", "main")
	run(work, "worktree", "remove", wt)
	if !merged("done") {
		t.Fatal("work committed on the branch and merged into the base does not read as merged")
	}
	// Committed on, then reset to the base: the work never landed.
	run(work, "checkout", "-q", "-b", "dropped")
	run(work, "commit", "-q", "--allow-empty", "-m", "thrown away")
	run(work, "reset", "-q", "--hard", "origin/main")
	run(work, "checkout", "-q", "main")
	if merged("dropped") {
		t.Fatal("a branch reset to the base after a commit reads as merged")
	}
}
