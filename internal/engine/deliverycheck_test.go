package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// V0.delivered: the host's checks. A push is a commit that a remote-tracking
// branch contains; a commit only on a local branch is refused. A file
// written is found relative to the thread's folder, with its size and
// digest.

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCheckPushedNeedsARemoteBranch(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote, work := filepath.Join(root, "remote.git"), filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", "-b", "main", remote)
	git(t, root, "init", "-q", "-b", "main", work)
	os.WriteFile(filepath.Join(work, "a"), []byte("a"), 0o644)
	git(t, work, "add", "a")
	git(t, work, "commit", "-q", "-m", "a")
	git(t, work, "remote", "add", "origin", remote)
	ctx := context.Background()

	head := git(t, work, "rev-parse", "HEAD")
	if _, _, err := checkPushed(ctx, []string{work}, head); err == nil || !strings.Contains(err.Error(), "push it first") {
		t.Fatalf("an unpushed commit: %v", err)
	}
	git(t, work, "push", "-q", "origin", "main")
	ref, proof, err := checkPushed(ctx, []string{"", filepath.Join(root, "nowhere"), work}, head)
	if err != nil || ref != head[:12] || proof != "on origin/main" {
		t.Fatalf("pushed: %q %q %v", ref, proof, err)
	}
	if _, _, err := checkPushed(ctx, []string{work}, "deadbeef"); err == nil || !strings.Contains(err.Error(), "no commit") {
		t.Fatalf("an unknown commit: %v", err)
	}
	if _, _, err := checkPushed(ctx, []string{work}, "--all"); err == nil {
		t.Fatal("an option was taken as a ref")
	}
}

func TestCheckWroteFindsTheFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("hello"), 0o644)
	p, proof, err := checkWrote(dir, "notes.md")
	if err != nil || p != filepath.Join(dir, "notes.md") || !strings.HasPrefix(proof, "5 B, sha256 2cf24dba5fb0") {
		t.Fatalf("wrote: %q %q %v", p, proof, err)
	}
	if _, _, err := checkWrote(dir, "missing.md"); err == nil {
		t.Fatal("a missing file was taken")
	}
	if _, proof, err := checkWrote(dir, dir); err != nil || proof != "a folder" {
		t.Fatalf("a folder: %q %v", proof, err)
	}
}
