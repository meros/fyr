// Package rowpr is the PR a thread's inbox row shows, for the agent's threads
// list (V0.threads-row-pr). It reads core's records; core never imports it
// (V0.core-hostkinds).
package rowpr

import (
	"fmt"

	"github.com/meros/fyr/internal/core"
)

// V0.threads-row-pr: the core.PR an agent's `threads` list names for a thread is
// the one its inbox row shows (web/src/pr.ts prUrgency, web/src/offers.ts
// headerPrs): of the open PRs of changes still in flight, the most urgent
// (failing > conflicts > changes requested > review required > ready >
// running); with none open, the newest core.PR. The main change's core.PR is the first
// one the thread got and keeps its place after it merged, so it is not it.

// prUrgency orders open PRs as the row does; lower is more urgent.
func prUrgency(p *core.PR) int {
	switch {
	case p.Checks == core.ChecksFail:
		return 0
	case p.Conflict:
		return 1
	case p.Review == "CHANGES_REQUESTED":
		return 2
	case p.Review == "REVIEW_REQUIRED":
		return 3
	case p.Checks == core.ChecksPending:
		return 5
	}
	return 4
}

// prWord is the row chip's word for p.
func prWord(p *core.PR) string {
	switch {
	case p.Merged():
		return "merged"
	case p.Closed():
		return "closed"
	case p.State == core.PRMissing:
		return "missing"
	case p.Conflict:
		return "conflicts"
	case p.Checks == core.ChecksFail:
		return "failing"
	case p.Review == "CHANGES_REQUESTED" || p.Review == "REVIEW_REQUIRED":
		return "review"
	case p.Checks == core.ChecksPending:
		return "running"
	}
	return "open"
}

// Of is the core.PR the thread's row shows among its shown changes, and how
// many other open PRs it has. Without an open one it is the newest core.PR of a
// change not dismissed, else main.
func Of(changes []core.Change, main *core.PR) (*core.PR, int) {
	var top, newest *core.Change
	open := 0
	for i := range changes {
		c := &changes[i]
		if c.PR == nil || c.Dismissed {
			continue
		}
		later := func(x *core.Change) bool { return !c.CreatedAt.Before(x.CreatedAt) }
		if newest == nil || later(newest) {
			newest = c
		}
		if !c.OpenPR() {
			continue
		}
		open++
		if top == nil || prUrgency(c.PR) < prUrgency(top.PR) || prUrgency(c.PR) == prUrgency(top.PR) && later(top) {
			top = c
		}
	}
	if top != nil {
		return top.PR, open - 1
	}
	if newest != nil {
		return newest.PR, 0
	}
	return main, 0
}

// Text is Of as one line: "core.PR #12 conflicts +2 open", or "".
func Text(changes []core.Change, main *core.PR) string {
	p, more := Of(changes, main)
	if p == nil {
		return ""
	}
	s := fmt.Sprintf("core.PR #%d %s", p.Number, prWord(p))
	if more > 0 {
		s += fmt.Sprintf(" +%d open", more)
	}
	return s
}
