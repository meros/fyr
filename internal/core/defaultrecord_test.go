// SPEC V0.105: a record on the repo's default branch is done at the next
// observation, so it neither stays on the board nor comes back.
package core

import "testing"

func TestRecordOnDefaultBranchIsDone(t *testing.T) {
	t.Parallel()
	// A record from before V0.95 (4) on main, still in flight (live data,
	// 16 Nov: git:github.com/meros/fyr#main~2, base origin/HEAD).
	open := legacyRecord(t, `{"id":"c_m","key":"git:github.com/o/r#main~2","kind":"code","title":"main","branch":"main","phase":"working","phaseBy":"observed",
		"targets":["repo:github.com/o/r"],"workspace":{"repo":"github.com/o/r","path":"/w/r","branch":"main","base":"origin/HEAD","head":"h1"}}`)
	g := GitFacts{Repo: "github.com/o/r", Path: "/w/r", Branch: "main", Base: "origin/HEAD", Head: "h2", Ahead: 1, Unpushed: 1}
	rs, c := observe(t, []*Change{open}, g, ct0)
	if c == nil || !c.IsDone() || c.Done.Reason != DoneDefaultBranch {
		t.Fatalf("observing the default branch left its record open: %+v", c)
	}
	if _, again := observe(t, rs, g, ct0); again != nil {
		t.Fatalf("the default branch made a record again: %+v", again)
	}

}
