package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMergeQueueFromMainCheckout runs merge-queue.sh -n from a plain clone
// (not a worktree), as Fyr's engine does: there --git-common-dir is the
// relative ".git", which named a file once the script was in the train's
// worktree (V0.merge-queue-abs-paths). gh and nix are fakes.
func TestMergeQueueFromMainCheckout(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	script, err := filepath.Abs("merge-queue.sh")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	env := append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = dir, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	// origin: main with one commit, and refs/pull/7/head one commit on.
	origin := filepath.Join(tmp, "origin.git")
	seed := filepath.Join(tmp, "seed")
	git(tmp, "init", "-q", "--bare", "-b", "main", origin)
	git(tmp, "init", "-q", "-b", "main", seed)
	write(t, filepath.Join(seed, "a"), "a\n")
	git(seed, "add", "a")
	git(seed, "commit", "-q", "-m", "a")
	git(seed, "push", "-q", origin, "main")
	write(t, filepath.Join(seed, "b"), "b\n")
	git(seed, "add", "b")
	git(seed, "commit", "-q", "-m", "b")
	git(seed, "push", "-q", origin, "HEAD:refs/pull/7/head")

	main := filepath.Join(tmp, "main")
	git(tmp, "clone", "-q", origin, main)

	bin := filepath.Join(tmp, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(bin, "gh"), `#!/bin/sh
case "$1 $2" in
"repo view") echo acme/fyr ;;
"pr list") echo "7 main" ;;
*) echo "fake gh: $*" >&2; exit 1 ;;
esac
`)
	write(t, filepath.Join(bin, "nix"), "#!/bin/sh\nexit 0\n")
	for _, f := range []string{"gh", "nix"} {
		if err := os.Chmod(filepath.Join(bin, f), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command("bash", script, "-n", "7")
	cmd.Dir = main
	cmd.Env = append(env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("merge-queue.sh -n 7 from the main checkout: %v\n%s", err, out)
	}
	for _, want := range []string{"merge-queue: train mq/train-7 = main + #7", "merge-queue: quick checks passed"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(main, ".git", "mq-7.heads")); err != nil {
		t.Errorf("heads file not in the main checkout's .git: %v", err)
	}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}
