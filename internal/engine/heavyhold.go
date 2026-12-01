package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/meros/fyr/internal/agent"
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
// longer (agent.GateHookTimeout).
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
	end    chan agent.HoldEnded
}

// HeavyAdmit answers the gate hook for c and holds the call while c waits
// (V0.heavy-hold-in-call). ctx ends the wait: its cause, an agent.HoldEnded,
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
		// V0.cancel-held-race: the call is held (addHeld) from its start, so
		// the owner's Cancel can end it while heavyGate runs: after the pool
		// queued the thread and before heavyGate read the queue back. heavyGate
		// then finds the thread neither held nor queued and lets the command
		// run, and the end waits unread. HeavyCancel sends the end before it
		// unqueues, so a thread found gone here finds it. That end wins, unless the thread
		// holds an admission: then it was admitted, and its own end gives the
		// admission back only when the command runs.
		select {
		case end := <-w.end:
			if !e.holdsAdmission(c.Thread) {
				e.noteRefused(c)
				return HeavyAnswer{Deny: e.holdEnded(c, end)}
			}
		default:
		}
		e.clearOwed(c.Thread)
		return HeavyAnswer{}
	}
	e.restoreHeldBy(c.Thread, prevBy, hadBy)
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
			var end agent.HoldEnded
			cause := context.Cause(ctx)
			if !errors.As(cause, &end) {
				end = agent.HoldEnded{Why: "the agent's process ended", Drop: true}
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
	by, ok := e.heldBy[thread]
	return by, ok
}

// restoreHeldBy puts back the actor heldByOf read.
func (e *Engine) restoreHeldBy(thread string, by subAgent, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !ok {
		delete(e.heldBy, thread)
		return
	}
	if e.heldBy == nil {
		e.heldBy = map[string]subAgent{}
	}
	e.heldBy[thread] = by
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
func (e *Engine) holdEnded(c HeavyCall, end agent.HoldEnded) string {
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

// holdsAdmission says the pool holds an admission for thread now.
func (e *Engine) holdsAdmission(thread string) bool {
	if e.Slots == nil {
		return false
	}
	_, ok := e.Slots.Holding(thread)
	return ok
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
	_, held := e.gateHeld[thread]
	_, rerun := e.rerunWait[thread]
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
	_, held := e.gateHeld[thread]
	delete(e.gateHeld, thread)
	delete(e.gateReleased, thread)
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
	e.heavyMu.Lock()
	g, seen := e.heavyGranted[c.Thread]
	e.heavyMu.Unlock()
	if seen && g.since.Equal(h.Since) {
		return
	}
	e.noteGrant(c)
}

// clearOwed forgets an owed wake: the thread ran a heavy command after all.
func (e *Engine) clearOwed(thread string) {
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	delete(e.heldOwed, thread)
}

func (e *Engine) addHeld(c HeavyCall) *heldWait {
	w := &heldWait{signal: make(chan struct{}, 1), end: make(chan agent.HoldEnded, 1)}
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	if e.heldCalls == nil {
		e.heldCalls = map[string]map[*heldWait]bool{}
	}
	if e.heldCalls[c.Thread] == nil {
		e.heldCalls[c.Thread] = map[*heldWait]bool{}
	}
	e.heldCalls[c.Thread][w] = true
	return w
}

func (e *Engine) dropHeld(c HeavyCall, w *heldWait) {
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	delete(e.heldCalls[c.Thread], w)
	if len(e.heldCalls[c.Thread]) == 0 {
		delete(e.heldCalls, c.Thread)
	}
}

// HeldCall says a tool call of thread waits at the gate now (the one queue's
// inCall).
func (e *Engine) HeldCall(thread string) bool {
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	return len(e.heldCalls[thread]) > 0
}

// wakeHeld signals thread's held calls that their turn may have come; true
// when one waits, and so no wake is owed: the call runs the command itself.
// A call that was denied with its place kept (the cap, the owner) is still
// owed its one wake, even when another held call takes the grant.
func (e *Engine) wakeHeld(thread string) bool {
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	for w := range e.heldCalls[thread] {
		select {
		case w.signal <- struct{}{}:
		default:
		}
	}
	owed := e.heldOwed[thread]
	delete(e.heldOwed, thread)
	return len(e.heldCalls[thread]) > 0 && !owed
}

// oweWake notes that a denied call of thread kept its place: the next grant
// or release wakes the thread.
func (e *Engine) oweWake(thread string) {
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	if e.heldOwed == nil {
		e.heldOwed = map[string]bool{}
	}
	e.heldOwed[thread] = true
}

// EndHeldCalls ends every held call of thread with a deny that names why
// (the owner's message, an interrupt, Cancel). drop: the thread leaves the
// queue too. It returns how many calls it ended.
func (e *Engine) EndHeldCalls(thread, why string, drop bool) int {
	e.heavyMu.Lock()
	defer e.heavyMu.Unlock()
	n := 0
	for w := range e.heldCalls[thread] {
		select {
		case w.end <- agent.HoldEnded{Why: why, Drop: drop}:
			n++
		default:
		}
	}
	return n
}
