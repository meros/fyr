package sweep

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/git/gittest"
)

// The sweep's git calls, argv and environment, stay as they are: a sweep
// that fetches the PR heads, pins and removes an idle pushed worktree, then
// Restore that makes it again.
func TestWorktreeSweepGitCalls(t *testing.T) {
	root, _, repo, wt, commit := sweepRepo(t)
	p := wt("pushed")
	commit(p, "pushed")
	runGit(t, p, "push", "-q", "origin", "pushed")
	head := runGit(t, p, "rev-parse", "HEAD")
	rec := gittest.Record(t, root)
	tp := &Temps{Dir: t.TempDir(), Now: func() time.Time { return time.Now().Add(48 * time.Hour) }, Auto: true, KV: &memKV{},
		Threads: func() []TempThread { return []TempThread{{ID: "t", Cwd: repo, Asleep: true}} },
		Cwds:    func() []string { return nil }}
	tp.Sweep(true)
	if exists(p) {
		t.Fatal("not removed")
	}
	if ok, err := tp.Restore(p); !ok || err != nil {
		t.Fatalf("restore: %v %v", ok, err)
	}
	got := strings.Join(rec.Lines(), "\n")
	got = strings.ReplaceAll(got, head[:7], "<short>")
	gittest.Golden(t, "testdata/gitcalls.golden", strings.Split(got, "\n"))
}
