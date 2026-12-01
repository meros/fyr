package agent

import (
	"context"
	"errors"
)

// V0.heavy-hold-in-call: the gate hook may hold a heavy Bash command until
// Fyr admits it. The call's context ends that wait: the owner's message or
// Stop, or the end of the process.

// GateHookTimeout is the CLI's timeout for the gate hook, in seconds: longer
// than the engine's cap on a held call (DefaultHeavyHoldCap, 10 min), so the
// CLI never times the hook out first (a timed-out hook would let the command
// run unadmitted).
const GateHookTimeout = 660

// HoldEnded is why a held call's wait ended before its admission: Why for the
// agent, and Drop when the thread leaves the queue too.
type HoldEnded struct {
	Why  string
	Drop bool
}

func (h HoldEnded) Error() string { return h.Why }

// The ends of a held call's wait.
var (
	holdOwnerMessage = HoldEnded{Why: "the owner's message ended Fyr's wait for room"}
	holdOwnerStop    = HoldEnded{Why: "the owner pressed Stop, which ended Fyr's wait for room"}
	holdProcessGone  = HoldEnded{Why: "the agent's process ended", Drop: true}
)

// BashAnswer is OnBash's answer: Deny refuses the command with that reason;
// Note is context for the agent when it runs (it waited, and why).
type BashAnswer struct {
	Deny, Note string
}

// holdCall registers a gate hook's wait on s for the call toolUse; done
// unregisters it. A call that did not run stays out of the owner's
// move-to-background (V0.background-on-message) until its result: it runs
// nothing to move.
func (m *Manager) holdCall(s *session, toolUse string) (ctx context.Context, done func(ran bool)) {
	ctx, cancel := context.WithCancelCause(context.Background())
	m.mu.Lock()
	if s.holds == nil {
		s.holds = map[*context.CancelCauseFunc]bool{}
	}
	key := &cancel
	s.holds[key] = true
	if toolUse != "" {
		if s.heldTools == nil {
			s.heldTools = map[string]bool{}
		}
		s.heldTools[toolUse] = true
	}
	gone := s.holdsGone
	m.mu.Unlock()
	if gone {
		cancel(holdProcessGone)
	}
	return ctx, func(ran bool) {
		m.mu.Lock()
		delete(s.holds, key)
		if ran {
			delete(s.heldTools, toolUse)
		}
		m.mu.Unlock()
		cancel(errors.New("answered"))
	}
}

// endHolds ends every held gate hook of s with why. A process end also ends
// the ones that come later.
func (m *Manager) endHolds(s *session, why HoldEnded) {
	if s == nil {
		return
	}
	m.mu.Lock()
	if why.Drop {
		s.holdsGone = true
	}
	fs := make([]context.CancelCauseFunc, 0, len(s.holds))
	for f := range s.holds {
		fs = append(fs, *f)
	}
	m.mu.Unlock()
	for _, f := range fs {
		f(why)
	}
}
