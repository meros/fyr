// The guard's log and its published view: guardOnce, guardRecord, publishGuard.

package engine

import (
	"log"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// guardLine is the guard's last log line for a key and when it was written.
type guardLine struct {
	msg string
	at  time.Time
}

// guardOnce logs a guard decision that repeats every tick (a skip, and why)
// once, and again when its text changes or a minute has passed, so the log
// shows each decision without a line per tick.
func (g *Guard) guardOnce(now time.Time, key, msg string) {
	g.engineMu.Lock()
	last, ok := g.guardLast[key]
	repeat := ok && last.msg == msg && now.Sub(last.at) < time.Minute
	if !repeat {
		g.guardLast[key] = guardLine{msg, now}
	}
	g.engineMu.Unlock()
	if !repeat {
		g.logf("guard: %s", msg)
	}
}

func (g *Guard) logf(format string, args ...any) {
	if g.Logf != nil {
		g.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// guardRecord adds a decision to the history the front shows (decision 0032).
func (g *Guard) guardRecord(ev resource.GuardEvent, sig resource.Signals) {
	g.host.invEvent(ev, sig) // V0.load-invariants
	if sig.Headroom != nil {
		h := *sig.Headroom
		ev.Headroom = &h
	}
	ev.Stall = string(sig.Stall)
	g.engineMu.Lock()
	g.guardEvents = append(g.guardEvents, ev)
	if n := len(g.guardEvents); n > guardKeep {
		g.guardEvents = append([]resource.GuardEvent(nil), g.guardEvents[n-guardKeep:]...)
	}
	g.engineMu.Unlock()
}

// GuardView is the guard's last published view (nil before the first tick).
// It waits for nothing: the pool reads it under its own lock.
func (g *Guard) GuardView() *resource.Guard { return g.guardPub.Load() }

// publishGuard builds the view at the end of a tick.
func (g *Guard) publishGuard(now time.Time) {
	g.engineMu.Lock()
	view := &resource.Guard{Short: g.gs.Short, Max: guard.MaxFreezes, RefreezeSec: int(guard.RefreezeAfter / time.Second),
		Events: append([]resource.GuardEvent{}, g.guardEvents...), // never nil: the front gets [], not null
		Rerun:  g.rerunView(now)}
	if g.gs.Short && !g.gs.ShortSince.IsZero() {
		t := g.gs.ShortSince
		view.ShortSince = &t
	}
	for thread, u := range g.gs.UndFroze {
		t := resource.GuardThread{Thread: thread, N: u.N, Capped: u.N >= guard.MaxFreezes}
		if f, ok := guard.FrozenUndeclared(g.gs.Frozen, thread); ok {
			t.Frozen = true
			at := f.At
			t.FrozenAt = &at
		} else if !u.ThawedAt.IsZero() && !t.Capped {
			if next := u.ThawedAt.Add(guard.RefreezeAfter); next.After(now) {
				t.NextAt = &next
			}
		}
		view.Threads = append(view.Threads, t)
	}
	g.engineMu.Unlock()
	view.Invariants = g.host.invariantView() // V0.load-invariants
	slices.SortFunc(view.Threads, func(a, b resource.GuardThread) int { return strings.Compare(a.Thread, b.Thread) })
	g.guardPub.Store(view)
}
