package git

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestCmdEnvAndArgs(t *testing.T) {
	c := Cmd(context.Background(), "/d", Opts{}, "status")
	if want := []string{"git", "-C", "/d", "status"}; !slices.Equal(c.Args, want) {
		t.Fatalf("args %v", c.Args)
	}
	for _, e := range []string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"} {
		if !slices.Contains(c.Env, e) {
			t.Fatalf("missing %s", e)
		}
	}
	if slices.Contains(c.Env, "GIT_OPTIONAL_LOCKS=0") {
		t.Fatal("locks off without the option")
	}
	c = Cmd(context.Background(), "", Opts{NoOptionalLocks: true, SSHBatch: true}, "fetch")
	if !slices.Equal(c.Args, []string{"git", "fetch"}) {
		t.Fatalf("args %v", c.Args)
	}
	for _, e := range []string{"GIT_OPTIONAL_LOCKS=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes"} {
		if !slices.Contains(c.Env, e) {
			t.Fatalf("missing %s", e)
		}
	}
}

// Run's error is git's own message.
func TestRunErrorIsGitsMessage(t *testing.T) {
	_, err := Run(context.Background(), t.TempDir(), Opts{}, "rev-parse", "--git-dir")
	if err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("err %v", err)
	}
}

func TestParseWorktrees(t *testing.T) {
	out := "worktree /r\nHEAD aaa\nbranch refs/heads/main\n\n" +
		"worktree /r/.claude/worktrees/x\nHEAD bbb\nbranch refs/heads/feat/x\nlocked\n\n" +
		"worktree /r/d\nHEAD ccc\ndetached\nlocked because\n"
	got := ParseWorktrees(out)
	want := []Worktree{
		{Path: "/r", Branch: "main", Head: "aaa"},
		{Path: "/r/.claude/worktrees/x", Branch: "feat/x", Head: "bbb", Locked: true},
		{Path: "/r/d", Head: "ccc", Locked: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
	if ParseWorktrees("") != nil {
		t.Fatal("empty output has worktrees")
	}
}
