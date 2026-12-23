package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// V0.train-script-from-main: the train runs the gate script as it is on
// origin/main, not the copy in a project checkout that is on an older commit.
func TestTrainRunsTheScriptOnOriginMain(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commitScript := func(dir, body string) {
		t.Helper()
		p := filepath.Join(dir, "scripts", "merge-queue.sh")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		git(dir, "add", "-A")
		git(dir, "commit", "-q", "-m", "script")
	}

	origin := filepath.Join(tmp, "origin.git")
	seed := filepath.Join(tmp, "seed")
	git(tmp, "init", "-q", "--bare", "-b", "main", origin)
	git(tmp, "init", "-q", "-b", "main", seed)
	commitScript(seed, "#!/bin/sh\necho 'merge-queue: train mq/train-1 = main + #1'\nexit 3\n")
	git(seed, "push", "-q", origin, "main")
	proj := filepath.Join(tmp, "proj")
	git(tmp, "clone", "-q", origin, proj)
	git(proj, "checkout", "-q", "--detach") // the project checkout stays here
	commitScript(seed, "#!/bin/sh\necho \"merge-queue: train mq/train-$1 = main + #$1\"\n")
	git(seed, "push", "-q", origin, "main")

	r := runTrainScript(context.Background(), proj, []int{1})
	if r.Err != nil || !r.OK {
		t.Fatalf("ran the checkout's stale script, not origin/main's: %+v", r)
	}
	// V0.train-script-etxtbsy: the temp script is never exec'd itself (a
	// fork holding its write fd made that fail with "text file busy"); bash
	// reads it, so it carries no exec bit and the gate above still passed.
	script, err := mainScript(context.Background(), proj)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(script)
	if fi, err := os.Stat(script); err != nil || fi.Mode()&0o111 != 0 {
		t.Fatalf("temp script mode = %v, %v; want no exec bit (run through bash)", fi.Mode(), err)
	}

	// The repo trains when origin/main has the script, whatever the
	// working tree holds: here the checkout is on a commit without it.
	bare := filepath.Join(tmp, "bare")
	git(tmp, "init", "-q", "-b", "main", bare)
	if err := os.WriteFile(filepath.Join(bare, "README"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(bare, "add", "-A")
	git(bare, "commit", "-q", "-m", "old")
	git(bare, "remote", "add", "origin", origin)
	git(bare, "fetch", "-q", "origin")
	git(bare, "remote", "set-url", "origin", "https://github.com/acme/app.git")
	if _, err := os.Stat(filepath.Join(bare, "scripts", "merge-queue.sh")); err == nil {
		t.Fatal("setup: the working tree has the script")
	}
	m := &MergeTrain{}
	if got := m.trainRepoOf(bare); got != "acme/app" {
		t.Fatalf("trainRepoOf = %q, want acme/app (origin/main has the script)", got)
	}
	git(bare, "remote", "set-url", "origin", origin)
	if got := (&MergeTrain{}).trainRepoOf(seed); got != "" {
		t.Fatalf("trainRepoOf(no origin) = %q, want none", got)
	}
}

func TestNoteTail(t *testing.T) {
	if got := noteTail("a\n\nb\nc\nd\n"); got != "b | c | d" {
		t.Fatalf("noteTail = %q", got)
	}
	if got := noteTail(""); got != "" {
		t.Fatalf("noteTail(empty) = %q", got)
	}
}
