package engine

import (
	"log"
	"time"

	"github.com/meros/fyr/internal/heavy"
)

// V0.late-admission: heavy work the gate did not see (its command matched no
// pattern, or the agent started it some other way) is flagged by the detector
// once its processes stay over the thresholds. When the pool has room for its
// class then, it is admitted after the fact, as the gate would have done: it
// takes a share like any job, its share counts in admission, and the guard no
// longer picks it first to freeze. When there is no room it stays unadmitted
// work, the first to freeze, as before.

// admitLate admits the flagged work that has a class and fits now. It never
// queues (a queue entry would wait for work that already runs) and never jumps
// the queue: TryAcquire refuses while anyone waits. Not while memory is short,
// not frozen work, not a thread that waits at the gate or for a rerun, and not
// a service. The sweep calls it before the guard's tick.
func (e *Engine) admitLate() {
	if e.Slots == nil || e.Slots.Off() {
		return
	}
	fl := e.flags()
	if len(fl) == 0 {
		return
	}
	e.mu.Lock()
	short := e.load.gs.Short
	skip := map[string]bool{}
	for _, f := range e.load.gs.Frozen {
		skip[f.Owner] = true
	}
	for th := range e.load.gateHeld {
		skip[th] = true
	}
	for th := range e.load.rerunWait {
		skip[th] = true
	}
	e.mu.Unlock()
	if short {
		return
	}
	for _, f := range fl {
		if f.Class == "" || f.Paused || f.Queued || skip[f.Thread] {
			continue
		}
		if _, ok := e.Slots.Holding(f.Thread); ok {
			continue
		}
		if e.GuardService != nil && e.GuardService(f.Thread) {
			continue
		}
		if !e.Slots.TryAcquire(f.Thread, heavy.KindOf(f.Class)) {
			continue
		}
		h, ok := e.Slots.Holding(f.Thread)
		if !ok {
			continue
		}
		e.load.heavyMu.Lock()
		e.load.heavyClass[f.Thread] = f.Class
		e.load.heavyBg[f.Thread] = true // no call carries it: its CPU says when it ends (the sweep)
		e.load.heavyGranted[f.Thread] = grantedClass{f.Class, h.Since}
		if e.load.heavyLate == nil {
			e.load.heavyLate = map[string]time.Time{}
		}
		e.load.heavyLate[f.Thread] = h.Since
		e.load.heavyMu.Unlock()
		if e.LateAdmitted != nil {
			e.LateAdmitted(f.Thread, f.Class, f.Needle)
		}
		log.Printf("heavy: admitted late thread=%s class=%q flagged_since=%s cmd=%q", f.Thread, f.Class, f.Since.Format("15:04:05"), f.Command)
	}
}

// HeavyLate says thread's hold now was taken late, for work that ran before
// Fyr admitted it (V0.late-admission); the queue's row says so.
func (e *Engine) HeavyLate(thread string) bool {
	h, ok := e.Slots.Holding(thread)
	if !ok {
		return false
	}
	e.load.heavyMu.Lock()
	defer e.load.heavyMu.Unlock()
	at, late := e.load.heavyLate[thread]
	return late && at.Equal(h.Since)
}
