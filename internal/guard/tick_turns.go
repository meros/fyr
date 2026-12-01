package guard

import (
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// startTurns freezes all of thread's units but the first that takes turns;
// false when the work has fewer than two, or the cgroups refused, and is
// frozen whole instead.
func (t *tick) startTurns(thread string) (resource.WorkUnit, int, bool) {
	units := t.in.View.Units(thread)
	if len(units) < 2 {
		return resource.WorkUnit{}, 0, false
	}
	first := turnTakers(units)[0]
	if !t.ask(Decision{Kind: Rotate, Thread: thread, Units: units, PID: first.PID}).OK {
		return resource.WorkUnit{}, 0, false
	}
	return first, len(units), true
}

// nextTurn runs at each tick of a freeze that takes turns. Every tick it
// applies the turn again, so a part started since is frozen too; when the turn
// is over, or its part ended, the next part in pid order gets one, as long as
// the swap-in rate measured during this turn says.
func (t *tick) nextTurn(f Frozen) Frozen {
	if f.Active == 0 {
		return f
	}
	now := t.in.Now
	units := t.in.View.Units(f.Owner)
	if len(units) == 0 {
		return f
	}
	at := -1
	for i, u := range units {
		if u.PID == f.Active {
			at = i
		}
	}
	over := now.Sub(f.TurnAt) >= f.Turn
	if at >= 0 && !over {
		t.emit(Decision{Kind: Rotate, Thread: f.Owner, Units: units, PID: f.Active})
		return f
	}
	takers := turnTakers(units)
	next := takers[0]
	for _, u := range takers {
		if u.PID > f.Active {
			next = u
			break
		}
	}
	faults := t.in.View.Faults(f.Owner)
	rate := 0.0
	if s := now.Sub(f.TurnAt).Seconds(); s > 0 && faults > f.Faults {
		rate = float64(faults-f.Faults) / s
	}
	turn := turnLength(next.RSS, rate)
	if !t.ask(Decision{Kind: Rotate, Thread: f.Owner, Units: units, PID: next.PID}).OK && len(units) > 1 {
		t.once("turn:"+f.Owner, "could not move the turn in thread="+f.Owner+": the cgroup refused")
		return f
	}
	// V0.sim-fixes (4): each frozen part's memory at its freeze, for the wake
	// rule; a part that ended is gone from it.
	parts := map[int]uint64{}
	for _, u := range units {
		switch {
		case u.PID == next.PID:
		case u.PID == f.Active:
			parts[u.PID] = u.RSS
		default:
			parts[u.PID] = max(f.Parts[u.PID], u.RSS)
		}
	}
	f.Parts = parts
	if next.PID != f.Active {
		t.log("guard: turn thread=%s pid=%d cmd=%q mem=%s turn=%s units=%d read_back=%s/s", f.Owner, next.PID, next.Command,
			resource.GB(float64(next.RSS)), turn.Round(time.Second), len(units), resource.GB(rate))
	}
	f.Active, f.TurnAt, f.Turn, f.Faults = next.PID, now, turn, faults
	return f
}

// frozenParts is, for work taking turns, the frozen parts' memory at their
// freeze and their memory now (V0.sim-fixes (4)). The thread's memory at the
// freeze (f.Mem) counted the part whose turn it is, which runs and is in the
// agents' memory already, and the parts that ended since: with one part left
// the work could never wake ("agents=0.8 GB + its 11.2 GB >= cap=12.0 GB").
func (t *tick) frozenParts(f Frozen) (atFreeze, now uint64) {
	for _, u := range t.in.View.Units(f.Owner) {
		if u.PID == f.Active {
			continue
		}
		at, ok := f.Parts[u.PID]
		if !ok {
			at = u.RSS // started since: frozen at the last turn's apply
		}
		atFreeze += max(at, u.RSS)
		now += u.RSS
	}
	return atFreeze, now
}
