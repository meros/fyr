package core

// Open work (decision 0053, V0.open-work): what of a thread's work is still
// open, wherever it lives. Core's rules ask one question, "is anything
// open?", and do not name a pull request or a branch: each source of work
// (an adapter) says which of its items are open. The forge (GitHub) gives
// its open pull requests, git gives a pushed branch with no PR whose commits
// have not landed. A new adapter joins adapters (adapter.go), and every
// rule that waits for work to end (workDone, settle when merged, a
// delivery) waits for it too.

import (
	"fmt"
)

// OpenItem is one piece of a thread's work that is still open.
type OpenItem struct {
	Source string // the adapter's name (SourceForge, SourceGit)
	Change string // the change it belongs to
	// What names it for the agent and the owner: "PR #12 is open",
	// "branch fix-x has not landed".
	What string
}

// OpenWork lists what of the thread's work is still open, on every adapter.
func OpenWork(t *Thread) []OpenItem {
	var out []OpenItem
	for _, a := range adapters {
		out = append(out, a.Open(t)...)
	}
	return out
}

// NothingOpen reports that no adapter has open work on the thread: the
// part of workDone (V0.203) that is not a run, a wait or the owner.
func NothingOpen(t *Thread) bool {
	for _, a := range adapters {
		if len(a.Open(t)) > 0 {
			return false
		}
	}
	return true
}

// openBranchItems is git's open work: each change with no PR whose branch
// has commits git has not shown on its base (Change.openBranch).
func openBranchItems(t *Thread) []OpenItem {
	var out []OpenItem
	for i := range t.Changes {
		if c := &t.Changes[i]; c.openBranch(t) {
			name := c.Branch
			if name == "" {
				name = c.Title
			}
			out = append(out, OpenItem{Source: SourceGit, Change: c.ID, What: fmt.Sprintf("branch %s has not landed", name)})
		}
	}
	return out
}

// openWorkLine is the open items in one line for a refusal: "PR #12 is
// open", "PR #12 is open and 1 more".
func openWorkLine(items []OpenItem) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0].What
	}
	return fmt.Sprintf("%s and %d more", items[0].What, len(items)-1)
}
