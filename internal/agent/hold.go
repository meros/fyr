package agent

import (
	"context"
	"errors"
	"github.com/meros/fyr/internal/core"
)

// the gate hook may hold a heavy Bash command until
// Fyr admits it. The call's context ends that wait: the owner's message or
// Stop, or the end of the process.

// GateHookTimeout is the CLI's timeout for the gate hook, in seconds: longer
// than the engine's cap on a held call (DefaultHeavyHoldCap, 55 min), so the
// CLI never times the hook out first (a timed-out hook would let the command
// run unadmitted).
const GateHookTimeout = 3600

// The ends of a held call's wait.
var (
	holdOwnerMessage = core.HoldEnded{Why: "the owner's message ended Fyr's wait for room"}
	holdOwnerStop    = core.HoldEnded{Why: "the owner pressed Stop, which ended Fyr's wait for room"}
	// the agent lives on in the runner and asks the next fyrd again, so its
	// thread keeps its place in the queue (V0.update-waits-for-work).
	holdHostStops   = core.HoldEnded{Why: "Fyr restarts"}
	holdProcessGone = core.HoldEnded{Why: "the agent's process ended", Drop: true}
)

// BashAnswer is OnBash's answer: Deny refuses the command with that reason;
// Note is context for the agent when it runs (it waited, and why).
type BashAnswer struct {
	Deny, Note string
}

// holdCall registers a gate hook's wait on s for the call toolUse; done
// unregisters it. A call that did not run stays out of the owner's
// move-to-background until its result: it runs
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
func (m *Manager) endHolds(s *session, why core.HoldEnded) {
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
