package engine

import (
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
)

// The host's one queue of heavy jobs (V0.heavy-queue). Four places kept their
// own wait: the pool's queue, the gate's hold, a killed job waiting to rerun,
// and the guard's frozen work. HeavyQueue reads them all into one list with
// one state per thread and one order, for GET /api/load; the owner's Run now
// and Cancel act on whichever of them holds the thread.

// ErrNotWaiting: the thread has no heavy job that waits (it ran, or another
// press got there first).
var ErrNotWaiting = errors.New("this thread has no heavy job waiting on this host")

// HeavyQueue is the host's heavy jobs: the running and stopped ones, then the
// waiting ones in the order they go (Place). Nil without a pool.
func (e *Engine) HeavyQueue() []resource.QueueEntry {
	if e.Slots == nil || e.Slots.Off() {
		return nil
	}
	s := e.Slots.Snapshot()
	e.heavyMu.Lock()
	class := make(map[string]string, len(e.heavyClass))
	for th, c := range e.heavyClass {
		class[th] = c
	}
	// V0.heavy-hold-in-call: the threads whose tool call waits at the gate,
	// read under heavyMu alone (never nested in mu).
	inCall := make(map[string]bool, len(e.heldCalls))
	for th, w := range e.heldCalls {
		inCall[th] = len(w) > 0
	}
	e.heavyMu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[string]bool{}
	entry := func(th string, st resource.QueueState) resource.QueueEntry {
		seen[th] = true
		f, front := e.heavyFront[th]
		return resource.QueueEntry{Thread: th, State: st, Class: class[th], Rank: e.ProjectRank(th), Front: front && st.Waiting(), FrontSeq: f, InCall: inCall[th] && st.Waiting()}
	}

	// The gate's hold, in its release order (gateBefore).
	held := make([]string, 0, len(e.gateHeld))
	for th := range e.gateHeld {
		if _, ok := e.threads[th]; ok {
			held = append(held, th)
		}
	}
	slices.SortFunc(held, func(a, b string) int {
		if e.gateBefore(a, b) {
			return -1
		}
		return 1
	})
	var gate []resource.QueueEntry
	for _, th := range held {
		t := e.gateHeld[th]
		st, why := resource.QueueTurn, "memory recovered; the held heavy commands run one at a time"
		switch {
		case t.killed != "":
			st, why = resource.QueueKilled, "killed to free memory; runs again when memory recovers"
		case e.gs.Short:
			st, why = resource.QueueHeld, "memory is short"
		}
		q := entry(th, st)
		q.Why, q.Since = why, t.at
		if t.class != "" {
			q.Class = t.class
		}
		gate = append(gate, q)
	}

	// The pool's queue, in its order.
	var pool []resource.QueueEntry
	for _, h := range s.Waiting {
		if seen[h.Owner] {
			continue
		}
		q := entry(h.Owner, resource.QueueQueued)
		q.Priority = h.Priority
		if h.Priority {
			q.Class, q.Front = h.Kind, false
		}
		q.Since = h.Since
		if at, ok := e.queuedAt[h.Owner]; ok {
			q.Since = at
		}
		q.Why = "the host has no room for it yet"
		if len(pool) == 0 && s.Why != "" {
			q.Why = s.Why
		}
		pool = append(pool, q)
	}

	// A killed job whose thread was told to run it again (the gate released
	// it), until its rerun is admitted.
	var reruns []resource.QueueEntry
	for th, job := range e.rerunWait {
		if seen[th] || e.threads[th] == nil {
			continue
		}
		q := entry(th, resource.QueueKilled)
		q.Class, q.Why = job, "killed to free memory; the agent was told to run it again"
		if t, ok := e.gateReleased[th]; ok {
			q.Since = t.at
		}
		reruns = append(reruns, q)
	}
	slices.SortFunc(reruns, func(a, b resource.QueueEntry) int { return a.Since.Compare(b.Since) })

	// The jobs that run or the guard froze, and undeclared work.
	var rest []resource.QueueEntry
	frozen := map[string]bool{}
	for _, f := range e.gs.Frozen {
		frozen[f.Owner] = true
	}
	for _, h := range s.Held {
		if seen[h.Owner] {
			continue
		}
		st, why := resource.QueueRunning, ""
		if frozen[h.Owner] {
			st, why = resource.QueuePaused, "memory is short; it resumes when memory recovers"
		}
		q := entry(h.Owner, st)
		q.Priority, q.Since, q.Why = h.Priority, h.Since, why
		if h.Priority {
			q.Class = h.Kind
		}
		rest = append(rest, q)
	}
	for _, u := range s.Undeclared {
		if seen[u.Thread] {
			continue
		}
		st, why := resource.QueueUnadmitted, "runs without admission"
		if u.Paused || frozen[u.Thread] {
			st, why = resource.QueuePaused, "ran without admission; memory is short"
		}
		q := entry(u.Thread, st)
		q.Command, q.Since, q.Why, q.Mem = u.Command, u.Since, why, u.Mem
		if !u.Matched {
			q.Class = ""
		}
		rest = append(rest, q)
	}

	// V0.heavy-queue: a Run now lasts while its thread waits.
	for th := range e.heavyFront {
		if !seen[th] {
			delete(e.heavyFront, th)
		}
	}
	return append(rest, resource.MergeQueue(pool, gate, reruns)...)
}

// waitingLocked says where thread's heavy job waits; pool is whether the
// pool's queue held it, read before mu (the pool is never asked under mu).
func (e *Engine) waitingLocked(thread string, pool bool) (bool, bool, bool) {
	_, gate := e.gateHeld[thread]
	_, rerun := e.rerunWait[thread]
	return pool, gate, rerun
}

// queued says thread waits in the pool's queue (not Fyr's own tests).
func (e *Engine) queued(thread string) bool {
	for _, h := range e.Slots.Snapshot().Waiting {
		if h.Owner == thread && !h.Priority {
			return true
		}
	}
	return false
}

// HeavyFront is the owner's Run now (V0.heavy-queue): thread's waiting job
// goes to the front of the pool's queue and of the gate's hold, ahead of the
// project order. It still waits for room and for memory: the pool admits it
// only when it fits, and the guard releases the gate one at a time only once
// memory has recovered. Nothing here bypasses the freeze or oomd guards.
func (e *Engine) HeavyFront(thread string) error {
	if e.Slots == nil || e.Slots.Off() {
		return ErrNotWaiting
	}
	inPool := e.queued(thread)
	e.mu.Lock()
	pool, gate, rerun := e.waitingLocked(thread, inPool)
	if !pool && !gate && !rerun {
		e.mu.Unlock()
		return ErrNotWaiting
	}
	if e.heavyFront == nil {
		e.heavyFront = map[string]uint64{}
	}
	e.heavyFrontSeq++
	e.heavyFront[thread] = e.heavyFrontSeq
	e.mu.Unlock()
	log.Printf("heavy queue: run now thread=%s pool=%t gate=%t rerun=%t", thread, pool, gate, rerun)
	if pool {
		e.Slots.Reorder([]string{thread})
		e.Slots.Fill() // admitted now only if it fits
		e.syncSlotQueue()
	}
	return nil
}

// cancelledText is the reason a held tool call is ended with on the owner's
// Cancel; the hook's deny adds "; it did not run" (V0.heavy-hold-in-call).
const cancelledText = "cancelled by the owner"

// HeavyCancel is the owner's Cancel (V0.heavy-queue): thread's waiting job
// leaves every place it waits in, and its agent is told once that the owner
// cancelled it and it did not run. A job that runs or is paused is not
// cancelled here.
func (e *Engine) HeavyCancel(thread string) error {
	if e.Slots == nil || e.Slots.Off() {
		return ErrNotWaiting
	}
	e.heavyMu.Lock()
	class := e.heavyClass[thread]
	e.heavyMu.Unlock()
	inPool := e.queued(thread)
	e.mu.Lock()
	pool, gate, rerun := e.waitingLocked(thread, inPool)
	if !pool && !gate && !rerun {
		e.mu.Unlock()
		return ErrNotWaiting
	}
	if t, ok := e.gateHeld[thread]; ok && t.class != "" {
		class = t.class
	}
	if job, ok := e.rerunWait[thread]; ok && class == "" {
		class = job
	}
	delete(e.gateHeld, thread)
	delete(e.gateReleased, thread)
	delete(e.rerunWait, thread)
	delete(e.heavyFront, thread)
	e.mu.Unlock()
	// V0.cancel-held-race: the held calls are ended before the thread leaves
	// the pool's queue. A call whose heavyGate reads the queue after the
	// Unqueue and finds the thread gone then finds the end too (HeavyAdmit);
	// ended after it, the call had already been let run.
	ended := e.endHeldCalls(thread, cancelledText)
	if pool {
		e.Slots.Unqueue(thread)
	}
	log.Printf("heavy queue: cancelled thread=%s class=%q pool=%t gate=%t rerun=%t", thread, class, pool, gate, rerun)
	if gate {
		e.setGateHold(thread, "")
	}
	e.syncSlotQueue()
	if ended > 0 {
		return nil // the held call's answer is the agent's one message
	}
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindHeavyCancelled, Thread: thread, Args: core.HeavyCancelledArgs{Class: class}}); err != nil {
		return fmt.Errorf("tell the agent: %w", err)
	}
	return nil
}

// endHeldCalls ends the thread's tool calls that wait inside the gate hook
// (V0.heavy-hold-in-call), answering them with reason; the thread already
// left every place it waited in, and drop says so to the hook. It says how
// many it ended.
func (e *Engine) endHeldCalls(thread, reason string) int { return e.EndHeldCalls(thread, reason, true) }
