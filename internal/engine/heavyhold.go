package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/meros/fyr/internal/core"
	"log"
	"time"
)

// V0.heavy-hold-in-call: a heavy command that cannot be admitted yet waits
// inside its tool call. The gate hook holds its answer until the pool grants
// the thread its admission or the gate releases it, and then lets the command
// run: no deny, no "[Fyr] … admitted now" wake, no rerun. A refusal used to
// end the agent's turn (about 85% of them), cost a wake and a rerun, and on a
// busy host the wake came minutes later or not at all.
//
// The hold keeps the thread where HeavyGate put it (the pool's queue, the
// gate's hold, the gate's paced release, a killed job's rerun), so the row
// shows it as waiting with the reason (V0.slot-queued-waits,
// V0.gate-hold-visible). A grant or a release that finds a held call signals
// it instead of waking the thread, and the call asks HeavyGate again. Past
// HeavyHoldCap the call is answered with today's deny: the place is kept, and
// the grant or release then wakes the thread once, as before.

// DefaultHeavyHoldCap is how long a heavy command waits in its tool call
// before the gate falls back to a deny. The hook's timeout in the CLI must be
// longer (the agent manager's GateHookTimeout).
const DefaultHeavyHoldCap = 10 * time.Minute

// HeavyAnswer is the gate hook's answer for a heavy command: Deny refuses it
// with that reason; Note, when it ran after a wait, says why time passed.
type HeavyAnswer struct {
	Deny, Note string
}

// heldWait is one tool call held at the gate: a grant or a release signals
// it, EndHeldCalls ends it.
type heldWait struct {
	signal chan struct{}
	end    chan core.HoldEnded
	// waiting: the gate refused the call once and it waits now, under
	// heavyMu. A call is registered before its first ask, so that a grant
	// during that ask signals it, but it counts as held only from here
	// (V0.heavy-hold-flake).
	waiting bool
}

// HeavyAdmit answers the gate hook for c and holds the call while c waits
// (V0.heavy-hold-in-call). ctx ends the wait: its cause, an core.HoldEnded,
// says how; any other end is the process's, and the thread leaves the queue.
func (e *Engine) HeavyAdmit(ctx context.Context, c HeavyCall) HeavyAnswer {
	if ctx == nil {
		ctx = context.Background()
	}
	w := e.addHeld(c)
	defer e.dropHeld(c, w)
	start := e.Now()
	// V0.subagent-admission: a refusal names the actor a later wake is for. A
	// held call is owed no wake, so its refusals leave the earlier actor; only
	// a deny names this one.
	prevBy, hadBy := e.heldByOf(c.Thread)
	r, why := e.heavyGate(c)
	if r == "" {
		e.clearOwed(c.Thread)
		if why != "" {
			// Queued and granted within this first look
			// (V0.heavy-gate-queued-race): the wait still counts.
			return HeavyAnswer{Note: e.waitedNote(start, why)}
		}
		return HeavyAnswer{}
	}
	e.restoreHeldBy(c.Thread, prevBy, hadBy)
	e.markWaiting(c, w) // V0.heavy-hold-flake: only now does the call wait
	limit := e.HeavyHoldCap
	if limit == 0 {
		limit = DefaultHeavyHoldCap
	}
	capT := time.NewTimer(limit)
	defer capT.Stop()
	log.Printf("guard: held in call thread=%s class=%q tool=%s: %s", c.Thread, c.Class, c.ToolUse, why)
	for {
		select {
		case <-w.signal:
		case end := <-w.end:
			e.noteRefused(c)
			return HeavyAnswer{Deny: e.holdEnded(c, end)}
		case <-ctx.Done():
			var end core.HoldEnded
			cause := context.Cause(ctx)
			if !errors.As(cause, &end) {
				end = core.HoldEnded{Why: "the agent's process ended", Drop: true}
			}
			e.noteRefused(c)
			return HeavyAnswer{Deny: e.holdEnded(c, end)}
		case <-capT.C:
			// A signal that came with the cap still counts: nothing else
			// would wake the thread for it.
			e.dropHeld(c, w)
			select {
			case <-w.signal:
				e.noteQueuedGrant(c)
				r2, _ := e.heavyGate(c)
				if r2 == "" {
					e.clearOwed(c.Thread)
					return HeavyAnswer{Note: e.waitedNote(start, why)}
				}
				r = r2
			default:
			}
			if !e.waitsSomewhere(c.Thread) {
				// V0.held-call-keeps-place: its place went while it was held
				// (an earlier sweep took it); the refusal says the place is
				// kept, so the call asks for it again first.
				r2, _ := e.heavyGate(c)
				if r2 == "" {
					e.clearOwed(c.Thread)
					return HeavyAnswer{Note: e.waitedNote(start, why)}
				}
				r = r2
				if !e.waitsSomewhere(c.Thread) {
					log.Printf("guard: hold cap thread=%s class=%q after %s: refused, and it waits nowhere", c.Thread, c.Class, limit)
				}
			}
			log.Printf("guard: hold cap thread=%s class=%q after %s: refused, its place kept", c.Thread, c.Class, limit)
			e.oweWake(c.Thread)
			e.noteRefused(c)
			return HeavyAnswer{Deny: r}
		}
		e.noteQueuedGrant(c)
		r2, why2 := e.heavyGate(c)
		if r2 == "" {
			e.clearOwed(c.Thread)
			log.Printf("guard: held call admitted thread=%s class=%q waited=%s", c.Thread, c.Class, e.Now().Sub(start).Round(time.Second))
			return HeavyAnswer{Note: e.waitedNote(start, why)}
		}
		e.restoreHeldBy(c.Thread, prevBy, hadBy)
		r = r2
		if why == "" {
			why = why2
		}
	}
}

// heldByOf is the actor a wake on thread is for now (V0.subagent-admission).
func (e *Engine) heldByOf(thread string) (subAgent, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	by, ok := e.load.heldBy[thread]
	return by, ok
}

// restoreHeldBy puts back the actor heldByOf read.
func (e *Engine) restoreHeldBy(thread string, by subAgent, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !ok {
		delete(e.load.heldBy, thread)
		return
	}
	if e.load.heldBy == nil {
		e.load.heldBy = map[string]subAgent{}
	}
	e.load.heldBy[thread] = by
}

// waitedNote is the line the agent gets with a command that waited: why time
// passed, so a timeout inside the job is not taken for its own fault.
func (e *Engine) waitedNote(start time.Time, why string) string {
	d := e.Now().Sub(start)
	var n string
	switch {
	case d < time.Minute:
		n = fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
	default:
		n = fmt.Sprintf("%d min", int(d.Round(time.Minute)/time.Minute))
	}
	if why == "" {
		return "Waited " + n + " in Fyr's heavy-job queue before it started."
	}
	return "Waited " + n + " in Fyr's heavy-job queue (" + why + ") before it started."
}

// holdEnded answers a held call whose wait the owner or the process ended.
func (e *Engine) holdEnded(c HeavyCall, end core.HoldEnded) string {
	if end.Drop {
		e.leaveQueue(c.Thread)
	}
	kept := e.waitsSomewhere(c.Thread)
	if kept {
		e.oweWake(c.Thread)
	}
	log.Printf("guard: held call ended thread=%s class=%q: %s (place kept=%t)", c.Thread, c.Class, end.Why, kept)
	head := fmt.Sprintf("Heavy job (%s): %s; it did not run.", c.Class, end.Why)
	if !kept {
		return head + " It is out of Fyr's heavy-job queue: run it again when you need it."
	}
	if c.Subagent {
		return head + " Its place in Fyr's heavy-job queue is kept." + subagentWait("it can run", "queued")
	}
	return head + " Its place in Fyr's heavy-job queue is kept: Fyr tells you in a [Fyr] message when it can run; run the command again then."
}

// waitsSomewhere says the thread still waits in the pool's queue or at the gate.
func (e *Engine) waitsSomewhere(thread string) bool {
	if e.Slots != nil {
		for _, w := range e.Slots.Snapshot().Waiting {
			if w.Owner == thread {
				return true
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, held := e.load.gateHeld[thread]
	_, rerun := e.load.rerunWait[thread]
	return held || rerun
}

// leaveQueue takes a thread whose held call ended for good out of the pool's
// queue and the gate's hold. An admission it holds stays: its own end gives it
// back.
func (e *Engine) leaveQueue(thread string) {
	if e.Slots != nil {
		if _, holds := e.Slots.Holding(thread); !holds {
			e.Slots.Release(thread)
		}
	}
	e.mu.Lock()
	_, held := e.load.gateHeld[thread]
	delete(e.load.gateHeld, thread)
	delete(e.load.gateReleased, thread)
	e.mu.Unlock()
	if held {
		e.setGateHold(thread, "")
	}
	e.syncSlotQueue()
}

// noteQueuedGrant notes an admission the pool granted while the call waited:
// the grant counts from now, when the command is about to run (noteGrant).
func (e *Engine) noteQueuedGrant(c HeavyCall) {
	if e.Slots == nil {
		return
	}
	h, ok := e.Slots.Holding(c.Thread)
	if !ok {
		return
	}
	e.load.heavyMu.Lock()
	g, seen := e.load.heavyGranted[c.Thread]
	e.load.heavyMu.Unlock()
	if seen && g.since.Equal(h.Since) {
		return
	}
	e.noteGrant(c)
}

// clearOwed forgets an owed wake: the thread ran a heavy command after all.
func (e *Engine) clearOwed(thread string) {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	delete(e.load.heldOwed, thread)
}

func (e *Engine) addHeld(c HeavyCall) *heldWait {
	w := &heldWait{signal: make(chan struct{}, 1), end: make(chan core.HoldEnded, 1)}
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	if e.load.heldCalls == nil {
		e.load.heldCalls = map[string]map[*heldWait]bool{}
	}
	if e.load.heldCalls[c.Thread] == nil {
		e.load.heldCalls[c.Thread] = map[*heldWait]bool{}
	}
	e.load.heldCalls[c.Thread][w] = true
	return w
}

func (e *Engine) dropHeld(c HeavyCall, w *heldWait) {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	delete(e.load.heldCalls[c.Thread], w)
	if len(e.load.heldCalls[c.Thread]) == 0 {
		delete(e.load.heldCalls, c.Thread)
	}
}

// HeldCall says a tool call of thread waits at the gate now (the one queue's
// inCall).
func (e *Engine) HeldCall(thread string) bool {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	return e.heldCallLocked(thread)
}

// heldCallLocked is HeldCall under heavyMu.
func (e *Engine) heldCallLocked(thread string) bool {
	for w := range e.load.heldCalls[thread] {
		if w.waiting {
			return true
		}
	}
	return false
}

// markWaiting notes that w's call was refused and waits now.
func (e *Engine) markWaiting(c HeavyCall, w *heldWait) {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	if e.load.heldCalls[c.Thread][w] {
		w.waiting = true
	}
}

// wakeHeld signals thread's held calls that their turn may have come; true
// when one waits, and so no wake is owed: the call runs the command itself.
// A call that was denied with its place kept (the cap, the owner) is still
// owed its one wake, even when another held call takes the grant.
//
// V0.heavy-hold-flake: inside the guard's tick the signal waits until the
// tick has stored its state. The guard releases the gate in guard.Run but
// stores "memory is fine" (gs.Short) only after it; a call signalled in
// between asked again, read "memory is short" and was held for another
// release.
func (e *Engine) wakeHeld(thread string) bool {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	if e.load.inGuard.Load() {
		if e.load.guardWakes == nil {
			e.load.guardWakes = map[string]bool{}
		}
		e.load.guardWakes[thread] = true
	} else {
		e.signalHeldLocked(thread)
	}
	owed := e.load.heldOwed[thread]
	delete(e.load.heldOwed, thread)
	return len(e.load.heldCalls[thread]) > 0 && !owed
}

// signalHeldLocked signals thread's held calls; under heavyMu.
func (e *Engine) signalHeldLocked(thread string) {
	for w := range e.load.heldCalls[thread] {
		select {
		case w.signal <- struct{}{}:
		default:
		}
	}
}

// guardDone delivers the signals the guard's tick held back
// (V0.heavy-hold-flake); call it after the tick stored its state.
func (e *Engine) guardDone() {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	e.load.inGuard.Store(false)
	for th := range e.load.guardWakes {
		e.signalHeldLocked(th)
	}
	e.load.guardWakes = nil
}

// oweWake notes that a denied call of thread kept its place: the next grant
// or release wakes the thread.
func (e *Engine) oweWake(thread string) {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	if e.load.heldOwed == nil {
		e.load.heldOwed = map[string]bool{}
	}
	e.load.heldOwed[thread] = true
}

// EndHeldCalls ends every held call of thread with a deny that names why
// (the owner's message, an interrupt, Cancel). drop: the thread leaves the
// queue too. It returns how many calls it ended.
func (e *Engine) EndHeldCalls(thread, why string, drop bool) int {
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	n := 0
	for w := range e.load.heldCalls[thread] {
		select {
		case w.end <- core.HoldEnded{Why: why, Drop: drop}:
			n++
		default:
		}
	}
	return n
}
