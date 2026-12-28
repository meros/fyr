package core

// The forge adapter (decision 0053): pull requests on GitHub, their checks
// and reviews, the merge asks, merges in flight, the train and auto-merge.
// Its rules live in the forge files (forgeFiles in forge_seam_test.go);
// the rest of core reaches the forge only through this adapter and the
// functions those files export to it.

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type forgeAdapter struct{}

func (forgeAdapter) Name() string              { return SourceForge }
func (forgeAdapter) Open(t *Thread) []OpenItem { return openPRItems(t) }

// Claims are the forge's waits: a change that is ready or stopped on a
// failure (the owner's move), a merge Fyr started that GitHub has not
// reported yet, and CI the thread waits on.
func (forgeAdapter) Claims(t *Thread, _ time.Time, on func(repo string) bool) []Claim {
	var out []Claim
	if c, n := threadNeed(t, on); n != nil {
		// a change that is ready, or stopped on a failure.
		out = append(out, Claim{Kind: ClaimNeed, Side: SideYours, State: Blocked, Group: needGroup(t, on),
			Reason: c.Title + ": " + n.Text, Word: n.Text, Subject: c.Title})
	}
	if s := mergingText(t); s != "" {
		// a merge Fyr started that GitHub has not
		// reported yet.
		out = append(out, Claim{Kind: ClaimMerging, Side: SideMoving, State: Waiting, Reason: s})
	}
	if r := ciWait(t); r != "" {
		// CI the thread waits on.
		out = append(out, Claim{Kind: ClaimCI, Side: SideMoving, State: Waiting, Reason: r})
	} else if r := branchUpdateWait(t, on); r != "" {
		out = append(out, Claim{Kind: ClaimCI, Side: SideMoving, State: Waiting, Reason: r})
	}
	return out
}

// HasForgeItem reports a change that holds a forge item (a PR), whatever
// its state.
func (c *Change) HasForgeItem() bool { return c != nil && c.PR != nil }

// OpenPR reports a PR of the thread that is open and still counts
// (Change.OpenPR).
func OpenPR(t *Thread) bool {
	return slices.ContainsFunc(t.Changes, func(c Change) bool { return c.OpenPR() })
}

// OpenPR is the one predicate of a PR that counts as open: GitHub shows it open, and the owner has not
// dismissed it, marked it done or ended it.
func (c *Change) OpenPR() bool {
	return c.PR.Open() && !c.Dismissed && !c.IsDone() && !c.Phase.Ended()
}

// PRWaitsOnCI reports an open PR (OpenPR) whose checks Fyr read as running.
// A PR never read waits on nothing: a repo with no CI, or one Fyr cannot
// read, must not wait for ever.
func (c *Change) PRWaitsOnCI() bool {
	return c.OpenPR() && c.PR.CIRunning() && c.PR.CheckedAt != nil
}

// CIRunning reports checks still going on the PR's head: pending, or failed
// while others still run. A red check does not
// end the head's CI: a fix job, or a slower check, may still change it.
func (p *PR) CIRunning() bool {
	return p.Checks == ChecksPending || (p.Checks == ChecksFail && p.ChecksDone < p.ChecksTotal)
}

// LandedCommit is the commit a landed change landed as on the forge (the
// merge commit) and its repository; empty when the forge has not said.
func (c *Change) LandedCommit() (sha, repo string) {
	if c == nil || c.PR == nil {
		return "", ""
	}
	return c.PR.MergeSHA, c.PR.Repo
}

// OpenMain is the main change while its PR is open (Change.OpenPR), or nil:
// an owner-done or ended main PR offers no "Settle when merged".
func OpenMain(t *Thread) *Change {
	if c := t.Main(); c != nil && c.OpenPR() {
		return c
	}
	return nil
}

// changeName names a change in a notice.
func changeName(c *Change) string {
	if c.PR != nil && c.PR.Number != 0 {
		return fmt.Sprintf("PR #%d", c.PR.Number)
	}
	return fmt.Sprintf("%q", c.Title)
}

// changeHead is what a fact about c is said on: the PR's head
// commit, else the newest revision, else the head the observer stored.
func changeHead(c *Change) string {
	if c.PR != nil && c.PR.Head != "" {
		return c.PR.Head
	}
	return RecordHead(c)
}

// ForgeMerged reports a change whose PR GitHub shows merged.
func (c *Change) ForgeMerged() bool { return c != nil && c.PR.Merged() }

// ForgeClosed reports a change whose PR GitHub shows closed without merging
// or missing.
func (c *Change) ForgeClosed() bool {
	return c != nil && c.PR != nil && (c.PR.Closed() || c.PR.State == PRMissing)
}

// ForgeURL returns the change's forge item URL (e.g. PR URL), or "".
func (c *Change) ForgeURL() string {
	if c == nil || c.PR == nil {
		return ""
	}
	return c.PR.URL
}

// forgeEndWord is how a fact notice names an ended change's end on the
// forge: "closed", "does not exist on GitHub", or "".
func forgeEndWord(c *Change) string {
	switch {
	case c.PR != nil && c.PR.State == PRMissing:
		return "does not exist on GitHub"
	case c.PR.Closed():
		return "closed"
	}
	return ""
}

// openPRItems is the forge's open work: each PR that counts as open
// (Change.OpenPR).
func openPRItems(t *Thread) []OpenItem {
	var out []OpenItem
	for i := range t.Changes {
		if c := &t.Changes[i]; c.OpenPR() {
			out = append(out, OpenItem{Source: SourceForge, Change: c.ID, What: changeName(c) + " is open"})
		}
	}
	return out
}

// ciWait is the reason a thread waits for CI, or "": a
// merge ask held for CI names the checks it waits on, else an open
// PR of a change still going whose checks the poller read as running (a PR
// never read has no checks yet: a repo with no CI must not wait).
func ciWait(t *Thread) string {
	for i := range t.Changes {
		if n := heldNeed(t, &t.Changes[i]); n != nil {
			// "Waiting for CI on #846: 2 of 5 checks done": the row's word
			// is before the colon, the count after it.
			c := t.Changes[i].PR
			if rest, ok := strings.CutPrefix(n.Text, "Waiting for CI"); ok && c != nil && c.Number > 0 {
				return fmt.Sprintf("Waiting for CI on #%d%s", c.Number, rest)
			}
			// A held ask that waits on something else than checks ("Waiting
			// for GitHub to read whether it can merge") keeps its own words.
			return n.Text
		}
	}
	// A held merge ask on a PR Fyr has not read into a change yet: it waits
	// all the same (workGoing counted it; the row said Finished).
	for _, d := range t.HeldAsks {
		if d.Effect == nil {
			continue
		}
		if _, why, _ := mergeGate(t, d); why != "" {
			return why
		}
		return "Waiting for CI"
	}
	for _, c := range t.Changes {
		if c.PRWaitsOnCI() {
			if p := c.PR; p.Checks == ChecksFail {
				// name the red check.
				return fmt.Sprintf("Waiting for CI on #%d: %d of %d checks done, %d failed", p.Number, p.ChecksDone, p.ChecksTotal, max(len(p.FailedChecks), 1))
			}
			return fmt.Sprintf("Waiting for CI on #%d", c.PR.Number)
		}
	}
	return ""
}

// ForgeBusy reports a change whose PR waits on CI, is being merged, or is
// updating its branch with main.
func (c *Change) ForgeBusy() bool { return c.PRWaitsOnCI() || c.InMerge() || BranchUpdateWaiting(c) }

// ForgeNumber is the change's PR number on the forge, or 0.
func (c *Change) ForgeNumber() int {
	if c == nil || c.PR == nil {
		return 0
	}
	return c.PR.Number
}

// ForgeRepo is the forge repository (owner/name) of the change's PR, or "".
func (c *Change) ForgeRepo() string {
	if c == nil || c.PR == nil {
		return ""
	}
	return c.PR.Repo
}

// forgeMergedAfter reports a change whose PR merged after cut.
func forgeMergedAfter(c *Change, cut time.Time) bool {
	return c.PR != nil && c.PR.MergedAt != nil && c.PR.MergedAt.After(cut)
}

// slimForge gives a slim copy of a change (slimChange) the PR facts a cold
// thread keeps.
func slimForge(out, c *Change) {
	if p := c.PR; p != nil {
		out.PR = &PR{URL: p.URL, Repo: p.Repo, Number: p.Number, Title: p.Title, State: p.State, Branch: p.Branch,
			Head: p.Head, MergeSHA: p.MergeSHA, MergedAt: p.MergedAt}
	}
}

// forgeStateLine is the PR line of a change in fyr_state.
func forgeStateLine(b *strings.Builder, c *Change) {
	p := c.PR
	if p == nil {
		return
	}
	fmt.Fprintf(b, "  PR #%d %s · checks %s", p.Number, p.State, p.Checks)
	if p.Review != "" {
		fmt.Fprintf(b, " · review %s", p.Review)
	}
	if p.UnresolvedThreads > 0 {
		fmt.Fprintf(b, " · %s", ThreadsReason(p.UnresolvedThreads))
	}
	if p.Conflict {
		b.WriteString(" · conflict")
	}
	fmt.Fprintf(b, " · %s\n", p.URL)
}

// forgeLink links the PR at url to the thread, on the branch of a change
// in its repo that tracks one (requestedChange).
func forgeLink(t *Thread, url, repo string, n int, now time.Time) {
	p := PR{URL: url, Repo: repo, Number: n, State: PROpen, Checks: ChecksPending}
	if c := trackingChange(t, repo); c != nil {
		p.Branch = c.Branch
	}
	PRObserved(t, p, now)
}

// forgeOpenPR observes a PR the agent named in evidence as open until
// GitHub says otherwise.
func forgeOpenPR(t *Thread, url, repo string, n int, now time.Time) *Change {
	return ChangePRObserved(t, PR{URL: url, Repo: repo, Number: n, State: PROpen, Checks: ChecksPending}, now)
}
