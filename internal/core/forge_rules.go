package core

// The forge's part of the Rules (decision 0053): a watch on a PR fact
// (checks, review, conflict) waits for GitHub to be read after it was armed.

import (
	"slices"
	"time"
)

// anchorPR anchors each PR fact the agent's watch reads to the PR read the
// change holds now (V0.checks-follow-head, #120): the watch holds only on a
// later read: one GitHub was asked for after now, and after the read the
// change holds. A watch armed right after a push would otherwise fire on
// the previous head's checks before the poller has read the new head. Only
// a PR Fyr polls is anchored, so a watch never waits on a read that does
// not come. It reports whether the watch reads one, so Fyr reads the PR at
// once.
func (w When) anchorPR(t *Thread, armed map[string]string, now time.Time) bool {
	read := false
	w.walk(func(x When) bool {
		if x.Kind != WhenCondition || !prFact(x.Type) {
			return false
		}
		c := FindChange(t, x.Change)
		if c == nil || !c.PR.Open() || c.PR.CheckedAt == nil || !slices.Contains(PRURLs(t, now), c.PRURL()) {
			return false
		}
		at := now
		if c.PR.CheckedAt.After(at) {
			at = *c.PR.CheckedAt
		}
		armed["pr:"+c.ID] = at.UTC().Format(time.RFC3339Nano)
		read = true
		return false
	})
	return read
}

// readAfter: the PR was read from GitHub after the anchored read at.
func readAfter(p *PR, at string) bool {
	t0, err := time.Parse(time.RFC3339Nano, at)
	return err != nil || (p.CheckedAt != nil && p.CheckedAt.After(t0))
}

// forgeUnread reports a condition on a PR fact that is not known yet: the
// watch was anchored to a read of the PR, and GitHub has not been read since
// (V0.checks-follow-head).
func forgeUnread(c *Change, w When, armed map[string]string) bool {
	at, ok := armed["pr:"+c.ID]
	return ok && prFact(w.Type) && c.PR.Open() && !readAfter(c.PR, at)
}
