package engine

import (
	"testing"

	"github.com/meros/fyr/internal/core"
)

// V0.stacked-merge-ask: the poller's read of an open PR carries the number of
// another open PR Fyr tracks in the same repo, in any thread, whose head is
// its base; a base no open tracked PR has as its head carries none.
func TestPRWatchMarksAnOpenBase(t *testing.T) {
	e, _, _ := bare(t)
	a, b := bareThread(t, e), bareThread(t, e)
	w := PRWatch{E: e}
	parent := "https://github.com/acme/app/pull/798"
	child := "https://github.com/acme/app/pull/803"
	w.Observe(a, core.PR{URL: parent, Repo: "acme/app", Number: 798, State: core.PROpen, Branch: "feat-a", Base: "main"})
	w.Observe(b, core.PR{URL: child, Repo: "Acme/App", Number: 803, State: core.PROpen, Branch: "feat-b", Base: "feat-a"})
	pr := func(id, url string) *core.PR {
		th, _ := e.Thread(id)
		for _, c := range th.Changes {
			if c.PR != nil && c.PR.URL == url {
				return c.PR
			}
		}
		t.Fatalf("no change for %s", url)
		return nil
	}
	if got := pr(b, child).BaseOpen; got != 798 {
		t.Fatalf("the child's open base: %d", got)
	}
	if got := pr(a, parent).BaseOpen; got != 0 {
		t.Fatalf("the parent's base main is no open PR: %d", got)
	}
	// The parent merges; the child, read again, has no open base.
	w.Observe(a, core.PR{URL: parent, Repo: "acme/app", Number: 798, State: core.PRMerged, Branch: "feat-a", Base: "main"})
	w.Observe(b, core.PR{URL: child, Repo: "acme/app", Number: 803, State: core.PROpen, Branch: "feat-b", Base: "feat-a"})
	if got := pr(b, child).BaseOpen; got != 0 {
		t.Fatalf("a merged parent still holds the child: %d", got)
	}
	// Another repo's PR with the same head branch does not count.
	w.Observe(a, core.PR{URL: "https://github.com/acme/other/pull/5", Repo: "acme/other", Number: 5, State: core.PROpen, Branch: "feat-c", Base: "main"})
	w.Observe(b, core.PR{URL: child, Repo: "acme/app", Number: 803, State: core.PROpen, Branch: "feat-b", Base: "feat-c"})
	if got := pr(b, child).BaseOpen; got != 0 {
		t.Fatalf("another repo's PR counted: %d", got)
	}
}
