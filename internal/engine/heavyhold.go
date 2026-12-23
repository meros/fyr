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
func (g *Guard) HeavyAdmit(ctx context.Context, c HeavyCall) HeavyAnswer {
	if ctx == nil {
		ctx = context.Background()
	}
	w := g.addHeld(c)
	defer g.dropHeld(c, w)
	start := g.host.Now()
	// V0.subagent-admission: a refusal names the actor a later wake is for. A
	// held call is owed no wake, so its refusals leave the earlier actor; only
	// a deny names this one.
	prevBy, hadBy := g.heldByOf(c.Thread)
	r, why := g.heavyGate(c)
	if r == "" {
		g.clearOwed(c.Thread)
		if why != "" {
			// Queued and granted within this first look
			// (V0.heavy-gate-queued-race): the wait still counts.
			return HeavyAnswer{Note: g.waitedNote(start, why)}
		}
		return HeavyAnswer{}
	}
	g.restoreHeldBy(c.Thread, prevBy, hadBy)
	g.markWaiting(c, w) // V0.heavy-hold-flake: only now does the call wait
	limit := g.HeavyHoldCap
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
			g.noteRefused(c)
			return HeavyAnswer{Deny: g.holdEnded(c, end)}
		case <-ctx.Done():
			var end core.HoldEnded
			cause := context.Cause(ctx)
			if !errors.As(cause, &end) {
				end = core.HoldEnded{Why: "the agent's process ended", Drop: true}
			}
			g.noteRefused(c)
			return HeavyAnswer{Deny: g.holdEnded(c, end)}
		case <-capT.C:
			// A signal that came with the cap still counts: nothing else
			// would wake the thread for it.
			g.dropHeld(c, w)
			select {
			case <-w.signal:
				g.noteQueuedGrant(c)
				r2, _ := g.heavyGate(c)
				if r2 == "" {
					g.clearOwed(c.Thread)
					return HeavyAnswer{Note: g.waitedNote(start, why)}
				}
				r = r2
			default:
			}
			if !g.waitsSomewhere(c.Thread) {
				// V0.held-call-keeps-place: its place went while it was held
				// (an earlier sweep took it); the refusal says the place is
				// kept, so the call asks for it again first.
				r2, _ := g.heavyGate(c)
				if r2 == "" {
					g.clearOwed(c.Thread)
					return HeavyAnswer{Note: g.waitedNote(start, why)}
				}
				r = r2
				if !g.waitsSomewhere(c.Thread) {
					log.Printf("guard: hold cap thread=%s class=%q after %s: refused, and it waits nowhere", c.Thread, c.Class, limit)
				}
			}
			log.Printf("guard: hold cap thread=%s class=%q after %s: refused, its place kept", c.Thread, c.Class, limit)
			g.oweWake(c.Thread)
			g.noteRefused(c)
			return HeavyAnswer{Deny: r}
		}
		g.noteQueuedGrant(c)
		r2, why2 := g.heavyGate(c)
		if r2 == "" {
			g.clearOwed(c.Thread)
			log.Printf("guard: held call admitted thread=%s class=%q waited=%s", c.Thread, c.Class, g.host.Now().Sub(start).Round(time.Second))
			return HeavyAnswer{Note: g.waitedNote(start, why)}
		}
		g.restoreHeldBy(c.Thread, prevBy, hadBy)
		r = r2
		if why == "" {
			why = why2
		}
	}
}

// heldByOf is the actor a wake on thread is for now (V0.subagent-admission).
func (g *Guard) heldByOf(thread string) (subAgent, bool) {
	g.engineMu.Lock()
	defer g.engineMu.Unlock()
	by, ok := g.heldBy[thread]
	return by, ok
}

// restoreHeldBy puts back the actor heldByOf read.
func (g *Guard) restoreHeldBy(thread string, by subAgent, ok bool) {
	g.engineMu.Lock()
	defer g.engineMu.Unlock()
	if !ok {
		delete(g.heldBy, thread)
		return
	}
	if g.heldBy == nil {
		g.heldBy = map[string]subAgent{}
	}
	g.heldBy[thread] = by
}

// waitedNote is the line the agent gets with a command that waited: why time
// passed, so a timeout inside the job is not taken for its own fault.
func (g *Guard) waitedNote(start time.Time, why string) string {
	d := g.host.Now().Sub(start)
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
func (g *Guard) holdEnded(c HeavyCall, end core.HoldEnded) string {
	if end.Drop {
		g.leaveQueue(c.Thread)
	}
	kept := g.waitsSomewhere(c.Thread)
	if kept {
		g.oweWake(c.Thread)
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
func (g *Guard) waitsSomewhere(thread string) bool {
	if g.Slots != nil {
		for _, w := range g.Slots.Snapshot().Waiting {
			if w.Owner == thread {
				return true
			}
		}
	}
	g.engineMu.Lock()
	defer g.engineMu.Unlock()
	_, held := g.gateHeld[thread]
	_, rerun := g.rerunWait[thread]
	return held || rerun
}

// leaveQueue takes a thread whose held call ended for good out of the pool's
// queue and the gate's hold. An admission it holds stays: its own end gives it
// back.
func (g *Guard) leaveQueue(thread string) {
	if g.Slots != nil {
		if _, holds := g.Slots.Holding(thread); !holds {
			g.Slots.Release(thread)
		}
	}
	g.engineMu.Lock()
	_, held := g.gateHeld[thread]
	delete(g.gateHeld, thread)
	delete(g.gateReleased, thread)
	g.engineMu.Unlock()
	if held {
		g.setGateHold(thread, "")
	}
	g.syncSlotQueue()
}

// noteQueuedGrant notes an admission the pool granted while the call waited:
// the grant counts from now, when the command is about to run (noteGrant).
func (g *Guard) noteQueuedGrant(c HeavyCall) {
	if g.Slots == nil {
		return
	}
	h, ok := g.Slots.Holding(c.Thread)
	if !ok {
		return
	}
	g.heavyMu.Lock()
	gr, seen := g.heavyGranted[c.Thread]
	g.heavyMu.Unlock()
	if seen && gr.since.Equal(h.Since) {
		return
	}
	g.noteGrant(c)
}

// clearOwed forgets an owed wake: the thread ran a heavy command after all.
func (g *Guard) clearOwed(thread string) {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	delete(g.heldOwed, thread)
}

func (g *Guard) addHeld(c HeavyCall) *heldWait {
	w := &heldWait{signal: make(chan struct{}, 1), end: make(chan core.HoldEnded, 1)}
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	if g.heldCalls == nil {
		g.heldCalls = map[string]map[*heldWait]bool{}
	}
	if g.heldCalls[c.Thread] == nil {
		g.heldCalls[c.Thread] = map[*heldWait]bool{}
	}
	g.heldCalls[c.Thread][w] = true
	return w
}

func (g *Guard) dropHeld(c HeavyCall, w *heldWait) {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	delete(g.heldCalls[c.Thread], w)
	if len(g.heldCalls[c.Thread]) == 0 {
		delete(g.heldCalls, c.Thread)
	}
}

// HeldCall says a tool call of thread waits at the gate now (the one queue's
// inCall).
func (g *Guard) HeldCall(thread string) bool {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	return g.heldCallLocked(thread)
}

// heldCallLocked is HeldCall under heavyMu.
func (g *Guard) heldCallLocked(thread string) bool {
	for w := range g.heldCalls[thread] {
		if w.waiting {
			return true
		}
	}
	return false
}

// markWaiting notes that w's call was refused and waits now.
func (g *Guard) markWaiting(c HeavyCall, w *heldWait) {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	if g.heldCalls[c.Thread][w] {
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
func (g *Guard) wakeHeld(thread string) bool {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	if g.inGuard.Load() {
		if g.guardWakes == nil {
			g.guardWakes = map[string]bool{}
		}
		g.guardWakes[thread] = true
	} else {
		g.signalHeldLocked(thread)
	}
	owed := g.heldOwed[thread]
	delete(g.heldOwed, thread)
	return len(g.heldCalls[thread]) > 0 && !owed
}

// signalHeldLocked signals thread's held calls; under heavyMu.
func (g *Guard) signalHeldLocked(thread string) {
	for w := range g.heldCalls[thread] {
		select {
		case w.signal <- struct{}{}:
		default:
		}
	}
}

// guardDone delivers the signals the guard's tick held back
// (V0.heavy-hold-flake); call it after the tick stored its state.
func (g *Guard) guardDone() {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	g.inGuard.Store(false)
	for th := range g.guardWakes {
		g.signalHeldLocked(th)
	}
	g.guardWakes = nil
}

// oweWake notes that a denied call of thread kept its place: the next grant
// or release wakes the thread.
func (g *Guard) oweWake(thread string) {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	if g.heldOwed == nil {
		g.heldOwed = map[string]bool{}
	}
	g.heldOwed[thread] = true
}

// EndHeldCalls ends every held call of thread with a deny that names why
// (the owner's message, an interrupt, Cancel). drop: the thread leaves the
// queue too. It returns how many calls it ended.
func (g *Guard) EndHeldCalls(thread, why string, drop bool) int {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	n := 0
	for w := range g.heldCalls[thread] {
		select {
		case w.end <- core.HoldEnded{Why: why, Drop: drop}:
			n++
		default:
		}
	}
	return n
}
