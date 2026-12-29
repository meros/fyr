package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// SPEC 8.4: a repo that adds scripts/merge-queue.sh to origin/main is
// discovered by MergeTrain.trainRepoOf without restarting fyrd: negative ("")
// cache entries expire after a bounded TTL.
func TestTrainRepoOfExpiresNegativeCache(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t",
			"GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t",
			"GIT_COMMITTER_EMAIL=t@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	origin := filepath.Join(tmp, "origin.git")
	seed := filepath.Join(tmp, "seed")
	git(tmp, "init", "-q", "--bare", "-b", "main", origin)
	git(tmp, "init", "-q", "-b", "main", seed)
	if err := os.WriteFile(filepath.Join(seed, "README"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(seed, "add", "-A")
	git(seed, "commit", "-q", "-m", "init")
	git(seed, "push", "-q", origin, "main")

	proj := filepath.Join(tmp, "proj")
	git(tmp, "clone", "-q", origin, proj)
	git(proj, "remote", "set-url", "origin", "https://github.com/acme/app.git")

	h := newHarness(t, time.Minute)
	var mu sync.Mutex
	cur := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	h.e.SetNow(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	})
	advance := func(d time.Duration) {
		mu.Lock()
		cur = cur.Add(d)
		mu.Unlock()
	}

	// Initially origin/main has no scripts/merge-queue.sh.
	if got := h.e.trainRepoOf(proj); got != "" {
		t.Fatalf("initial trainRepoOf = %q, want empty", got)
	}

	// Now scripts/merge-queue.sh lands on origin/main and the clone fetches it.
	scriptPath := filepath.Join(seed, "scripts", "merge-queue.sh")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil { // never run
		t.Fatal(err)
	}
	git(seed, "add", "-A")
	git(seed, "commit", "-q", "-m", "add merge-queue")
	git(seed, "push", "-q", origin, "main")
	git(proj, "remote", "set-url", "origin", origin)
	git(proj, "fetch", "-q", "origin", "main")
	git(proj, "remote", "set-url", "origin", "https://github.com/acme/app.git")

	// Shortly after the negative lookup, the negative cache still holds.
	advance(time.Minute)
	if got := h.e.trainRepoOf(proj); got != "" {
		t.Fatalf("within TTL trainRepoOf = %q, want cached empty", got)
	}

	// Once the negative TTL expires, trainRepoOf re-checks and discovers the repo.
	advance(15 * time.Minute)
	if got := h.e.trainRepoOf(proj); got != "acme/app" {
		t.Fatalf("after TTL trainRepoOf = %q, want acme/app", got)
	}
}
