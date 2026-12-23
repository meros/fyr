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
func (g *Guard) admitLate() {
	if g.Slots == nil || g.Slots.Off() {
		return
	}
	fl := g.flags()
	if len(fl) == 0 {
		return
	}
	g.engineMu.Lock()
	short := g.gs.Short
	skip := map[string]bool{}
	for _, f := range g.gs.Frozen {
		skip[f.Owner] = true
	}
	for th := range g.gateHeld {
		skip[th] = true
	}
	for th := range g.rerunWait {
		skip[th] = true
	}
	g.engineMu.Unlock()
	if short {
		return
	}
	for _, f := range fl {
		if f.Class == "" || f.Paused || f.Queued || skip[f.Thread] {
			continue
		}
		if _, ok := g.Slots.Holding(f.Thread); ok {
			continue
		}
		if g.GuardService != nil && g.GuardService(f.Thread) {
			continue
		}
		if !g.Slots.TryAcquire(f.Thread, heavy.KindOf(f.Class)) {
			continue
		}
		h, ok := g.Slots.Holding(f.Thread)
		if !ok {
			continue
		}
		g.heavyMu.Lock()
		g.heavyClass[f.Thread] = f.Class
		g.heavyBg[f.Thread] = true // no call carries it: its CPU says when it ends (the sweep)
		g.heavyGranted[f.Thread] = grantedClass{f.Class, h.Since}
		if g.heavyLate == nil {
			g.heavyLate = map[string]time.Time{}
		}
		g.heavyLate[f.Thread] = h.Since
		g.heavyMu.Unlock()
		if g.LateAdmitted != nil {
			g.LateAdmitted(f.Thread, f.Class, f.Needle)
		}
		log.Printf("heavy: admitted late thread=%s class=%q flagged_since=%s cmd=%q", f.Thread, f.Class, f.Since.Format("15:04:05"), f.Command)
	}
}

// HeavyLate says thread's hold now was taken late, for work that ran before
// Fyr admitted it (V0.late-admission); the queue's row says so.
func (g *Guard) HeavyLate(thread string) bool {
	h, ok := g.Slots.Holding(thread)
	if !ok {
		return false
	}
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	at, late := g.heavyLate[thread]
	return late && at.Equal(h.Since)
}
