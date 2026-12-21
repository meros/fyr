package gitwt

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/git/gittest"
)

// The git calls of MakeWorktree and Facts, argv and environment, stay as
// they are.
func TestGitCallsOfMakeWorktreeAndFacts(t *testing.T) {
	work, run := gitRepo(t)
	root := filepath.Dir(work)
	run(work, "branch", "old")
	base := run(work, "rev-parse", "origin/main")
	rec := gittest.Record(t, root)
	ctx := context.Background()
	ws, err := MakeWorktree(ctx, WorktreeReq{Dir: work, Branch: "feat/a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MakeWorktree(ctx, WorktreeReq{Dir: work, Branch: "old"}); err != nil {
		t.Fatal(err)
	}
	if _, err := MakeWorktree(ctx, WorktreeReq{Dir: work, Branch: "feat/a"}); err != nil {
		t.Fatal(err)
	}
	Facts(ws.Path)
	got := strings.ReplaceAll(strings.Join(rec.Lines(), "\n"), base, "<base>")
	gittest.Golden(t, "testdata/gitcalls.golden", strings.Split(got, "\n"))
}
