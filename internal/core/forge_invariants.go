package core

// The forge's invariants (decision 0053): what a change's PR and its
// observed phase and conditions must agree on.

import (
	"fmt"
)

// forgeChangeProblems are the problems of one change's PR record.
func forgeChangeProblems(c *Change) []string {
	var probs []string
	if c.PR != nil && c.PhaseBy == ByObserved {
		switch c.PR.State {
		case PROpen:
			if c.Phase != PhaseReview {
				probs = append(probs, fmt.Sprintf("change %s OPEN PR has observed phase %s", c.ID, c.Phase))
			}
		case PRMerged:
			if c.Phase != PhaseLanded && c.Phase != PhaseLive {
				probs = append(probs, fmt.Sprintf("change %s MERGED PR has observed phase %s", c.ID, c.Phase))
			}
		case PRClosed, PRMissing:
			if c.Phase != PhaseAbandoned {
				probs = append(probs, fmt.Sprintf("change %s %s PR has observed phase %s", c.ID, c.PR.State, c.Phase))
			}
		}
	}
	if c.PR != nil && !c.PR.Open() {
		for _, k := range c.Conditions {
			if k.Type == CondChecks || k.Type == CondReview || k.Type == CondConflict || k.Type == CondMerge {
				probs = append(probs, fmt.Sprintf("change %s non-OPEN PR (%s) still has %s condition", c.ID, c.PR.State, k.Type))
				break
			}
		}
	}
	return probs
}

// transPollStoleSeen: routine polling of an already-open PR with no new
// blocker must never flip Seen -> Done.
func transPollStoleSeen(s *reduceStep) string {
	if s.in.Kind != KindPRObserved {
		return ""
	}
	p, ok := s.in.Args.(PR)
	if !ok || !p.Open() {
		return ""
	}
	if ComputeWith(s.beforeT, s.beforeV, s.now, s.on).State != Seen || ComputeWith(s.afterT, s.afterV, s.now, s.on).State != Done {
		return ""
	}
	existedOpen := false
	for i := range s.beforeT.Changes {
		bc := &s.beforeT.Changes[i]
		if bc.PR.Open() && bc.Phase == PhaseReview && (p.URL == "" || bc.PR.URL == p.URL) {
			existedOpen = true
			break
		}
	}
	for i := range s.afterT.Changes {
		ac := &s.afterT.Changes[i]
		ab := ac.Blocking()
		if ab == "" {
			continue
		}
		if bc := FindChange(s.beforeT, ac.ID); bc == nil || bc.Blocking() != ab {
			return "" // a new blocker explains the move
		}
	}
	if !existedOpen {
		return ""
	}
	return fmt.Sprintf("pr=%s checks=%s moved Seen->Done without new blocker", p.URL, p.Checks)
}
