package core

// V0.fresh-ci (SPEC 8.4): a green check counts for auto-merge only when it
// tested the PR's head merged with the main the PR lands on now. A green
// that ran on an older main says nothing about the tree the merge makes:
// main may have gained a commit that the PR breaks without a textual
// conflict (a moved type, a renamed function), and GitHub's merge state
// does not see that.
//
// The poller's batched read (V0.178) carries what decides it, on the PR:
// Main and MainAt (the default branch's tip and its commit time), CIBase
// (the main a merge train's local/test names) and CIAt (when the oldest
// green pull_request run was created: that run checks out the merge ref
// GitHub made at that moment, and a re-run keeps it).

// CIStaleWhy is the line a merge card and the agent read when a PR's green
// ran on an older main.
const CIStaleWhy = "CI ran on an older main"

// TrainFresh is a passed merge train's word on a member (V0.fresh-ci): the
// train tested Head on its main, and main has since moved only by merges of
// the members before it, so Head on Main is the tree the gate tested.
type TrainFresh struct {
	Head string `json:"head"`
	Main string `json:"main"`
}

// CIStale is CIStaleWhy when c's PR is green on a run that did not see the
// main it would merge into now, or "" when its CI is fresh or the rule does
// not apply (no green, no CI, a stacked PR, or a PR no read of main is known
// for).
func CIStale(c *Change) string {
	if c == nil || c.PR == nil {
		return ""
	}
	p := c.PR
	if !p.Open() || p.Checks != ChecksPass || p.Stacked {
		return ""
	}
	if p.Main == "" && !p.MainUnread {
		return "" // a snapshot that predates the rule, or a repo whose main the read did not name
	}
	if ciFresh(p) {
		return ""
	}
	if f := c.TrainFresh; f != nil && SameHead(p.Head, f.Head) && SameHead(p.Main, f.Main) {
		return ""
	}
	return CIStaleWhy
}

// ciFresh: the read saw main, and a green on the head tested that main: a
// merge train's local/test built on it (a), or every green pull_request run
// was created after main got its tip (b).
func ciFresh(p *PR) bool {
	if p.Main == "" {
		return false
	}
	if p.CIBase != "" && SameHead(p.Main, p.CIBase) {
		return true
	}
	return p.CIAt != nil && p.MainAt != nil && !p.CIAt.Before(*p.MainAt)
}
