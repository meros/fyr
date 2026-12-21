package core

// The forge's inputs (decision 0053): a PR Fyr read from GitHub, a PR the
// agent names with change_open or that its CLI printed, and the repair of
// an older record's PR conditions at a restart.

import (
	"time"
)

// forgeChangeOpen gives the change the agent opened with a PR URL its PR
// (change_open {pr}), and returns the change as it is now.
func forgeChangeOpen(t *Thread, c *Change, a ChangeOpenArgs, now time.Time) *Change {
	if a.PR == "" {
		return c
	}
	repo, n := parsePRURL(a.PR)
	pr := PR{URL: a.PR, Repo: repo, Number: n, State: PROpen, Checks: ChecksPending, Branch: c.Branch}
	group := c.Group
	if t.MainPR() == nil {
		// The first PR is also the thread's main PR (the PR tab, the merge gate).
		PRObserved(t, pr, now)
	} else if cur := changeByPR(t, a.PR); cur == nil || cur.PR == nil || cur.PR.CheckedAt == nil {
		if pc := ChangePRObserved(t, pr, now); pc != nil && pc.Group == "" && group != "" {
			pc.Group = group
		}
	}
	if updated := FindChange(t, c.ID); updated != nil {
		return updated
	}
	return c
}

// reducePRObserved is pr.observed: a PR as GitHub reported it.
func reducePRObserved(r Rec, in Input, now time.Time) (Result, error) {
	p, err := argsOf[PR](in)
	if err == nil {
		ChangePRObserved(r.T, p, now) // #32: the PR lives on its change
		linkIssuesOf(r.T, p, now)     // V0.thread-issues
	}
	return Result{}, err
}

// forgeDigest observes the PRs the agent's CLI printed in one message.
func forgeDigest(t *Thread, a DigestArgs, now time.Time) {
	prs := a.PRs
	if len(prs) == 0 && a.PR != nil {
		prs = []PR{*a.PR}
	}
	for _, pr := range prs {
		if p := t.MainPR(); p == nil || p.URL != pr.URL {
			PRObserved(t, pr, now)
		}
	}
}

// forgeRestartRepair drops the PR conditions an older build may have left on
// a PR that is no longer open (decision 0018), so the load check is clean.
func forgeRestartRepair(t *Thread) {
	for i := range t.Changes {
		if c := &t.Changes[i]; c.PR != nil && !c.PR.Open() {
			dropConditions(c, CondChecks, CondReview, CondConflict, CondMerge)
		}
	}
}

// PRObserved links a PR to the thread as its main PR (#32): the agent opened
// or named it. Its code change keeps the snapshot and becomes the thread's
// main change. A PR the owner dismissed never comes back (V0.36), and a link
// never overwrites what GitHub already reported about the PR.
func PRObserved(t *Thread, p PR, now time.Time) {
	c := changeByPR(t, p.URL)
	if c != nil && c.Dismissed {
		return
	}
	if c == nil || c.PR == nil || c.PR.CheckedAt == nil || p.CheckedAt != nil {
		c = ChangePRObserved(t, p, now)
	}
	if c != nil {
		t.MainChange = c.ID
	}
}

// forgePR is the PR URL the agent gave change_open, or "".
func (a ChangeOpenArgs) forgePR() string { return a.PR }
