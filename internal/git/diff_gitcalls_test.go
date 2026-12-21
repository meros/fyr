package git

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/git/gittest"
)

// The git calls of Summary, FilePatch and SinceSeen, argv and environment,
// stay as they are.
func TestGitCallsOfSummaryAndPatch(t *testing.T) {
	dir := repo(t, "main")
	write(t, dir, "a.txt", "changed\n")
	write(t, dir, "new.txt", "new\n")
	head := git(t, dir, "rev-parse", "HEAD")
	root, _ := filepath.EvalSymlinks(dir)
	rec := gittest.Record(t, root)
	ctx := context.Background()
	c, err := Summary(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FilePatch(ctx, dir, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := FilePatch(ctx, dir, "new.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := SinceSeen(ctx, dir, c, Seen{Head: head}); err != nil {
		t.Fatal(err)
	}
	if _, err := FilePatchSince(ctx, dir, "a.txt", head); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(rec.Lines(), "\n")
	got = strings.ReplaceAll(strings.ReplaceAll(got, dir, "$ROOT"), head, "<head>")
	gittest.Golden(t, "testdata/diff_gitcalls.golden", strings.Split(got, "\n"))
}
