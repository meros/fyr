package guard

import (
	"fmt"
	"slices"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// The thaw half of the guard's tick: what becomes of each freeze, the wake
// rule, and the thaws' records and notices.

// judgeFreezes sorts this tick's freezes: the ones to keep, the ones to thaw,
// and the ones newly kept past FreezeMax (told once, by tellKept). It logs
// once why a freeze it keeps is kept.
func (t *tick) judgeFreezes(frozen []Frozen, sig resource.Signals, mem guardMemory) (keep []Frozen, thaws []thawing, pastMax []Frozen) {
	now, v := t.in.Now, t.in.View
	for _, f := range frozen {
		var flagged []resource.Undeclared
		if f.Undeclared {
			flagged = t.flags
		}
		holding := stillHolding(f, flagged, t.in.Held)
		// A freeze whose cgroup holds no process any more (the work ended or
		// was killed) holds nothing; release it at once instead of letting it
		// block every other freeze for ten minutes. V0.guard-tidy: a job's too.
		emptied := v.Empty(f.Owner, f.Undeclared)
		// V0.guard-tidy: past FreezeMax only the agents' own critical stall
		// holds the work (the host's can come from the desktop, which the
		// frozen work does not feed), and not past FreezeCeiling unless the
		// work is rerunnable: then V0.rerun-classes's kill ends it.
		vd := judgeFrozen(mem, frozenFacts{holding: holding, emptied: emptied, age: now.Sub(f.At), rerunnable: now.Sub(f.At) >= FreezeCeiling && t.rerunEntry(f) != ""},
			func() (bool, string) { return t.roomToThaw(f, sig) })
		switch vd.why {
		case whyEnded:
			t.once("ended:"+f.Owner, fmt.Sprintf("keeping thread=%s frozen: its hold or episode ended but its work is still there, and memory stalls critically (%s)", f.Owner, SignalsLine(sig)))
		case whyNoRoom:
			t.once("pastmax:"+f.Owner, fmt.Sprintf("keeping thread=%s frozen past the %s limit: %s; it thaws when it fits, or at %s", f.Owner, FreezeMax, vd.room, FreezeCeiling))
		case whyCritical:
			t.once("pastmax:"+f.Owner, fmt.Sprintf("keeping thread=%s frozen past the %s limit: the agents' memory stalls critically (%s); it thaws when the stall is below critical, or at %s", f.Owner, FreezeMax, SignalsLine(sig), FreezeCeiling))
		}
		switch vd.act {
		case actThaw:
			thaws = append(thaws, thawing{f: f, holding: holding, emptied: emptied, ceiling: vd.ceiling})
			continue
		case actKeepPastMax:
			if !f.PastMax {
				f.PastMax = true
				pastMax = append(pastMax, f)
			}
		}
		keep = append(keep, f)
	}
	return keep, thaws, pastMax
}

// wake moves the oldest kept freeze of the highest project rank
// (V0.guard-priority) to the thaws when the wake rules let it
// (V0.guard-wake, decision 0036 E3, Buck2's rule): it wakes first, at most
// one each WakeEvery, once the stall has been below elevated for ThawAfterOK
// and it fits under the cap. V0.sim-fixes (3): when the frozen work is all
// the heavy work left (the rest ended), it wakes at once unless memory stalls
// critically: nothing runs that it could take memory from. frozen is what
// was frozen at the start of the tick.
func (t *tick) wake(keep []Frozen, thaws []thawing, frozen []Frozen, sig resource.Signals, mem guardMemory, clk wakeClock) ([]Frozen, []thawing) {
	now, st := t.in.Now, &t.st
	if wakesAlone(len(keep), len(thaws), mem, now.Sub(clk.lastWake), func() int { return len(RunningHeavy(t.in.Held, t.flags, frozen)) }) {
		i := t.wakeFirst(keep)
		thaws = append(thaws, thawing{f: keep[i], holding: true, woke: "no other heavy work runs"})
		keep = slices.Delete(slices.Clone(keep), i, i+1)
		st.LastWake = now
	}
	if !wakeDue(len(keep), len(thaws), clk.okSince, clk.lastWake, now) {
		return keep, thaws
	}
	i := t.wakeFirst(keep)
	f := keep[i]
	resident := t.in.View.Mem(f.Owner) // V0.wake-once: what of the agents' memory is the frozen thread's own
	w := f
	if f.Active != 0 {
		w.Mem, resident = t.frozenParts(f)
	}
	ok, why := wakeable(w, sig, clk.capNow, resident)
	if !ok {
		t.once("wake:"+f.Owner, fmt.Sprintf("not waking thread=%s yet: %s", f.Owner, why))
		return keep, thaws
	}
	st.LastWake = now
	return slices.Delete(slices.Clone(keep), i, i+1), append(thaws, thawing{f: f, holding: true, woke: why})
}

// wakeFirst is the index in keep of the freeze that wakes first: the oldest
// of the highest project rank (V0.guard-priority; the oldest, before).
func (t *tick) wakeFirst(keep []Frozen) int {
	best := 0
	for i := range keep {
		if t.rank(keep[i].Owner) > t.rank(keep[best].Owner) {
			best = i
		}
	}
	return best
}

// applyThaws thaws each of thaws: first the state of all of them (the thaw
// cap's clock, a job's idle clock, an episode's slice), then, each in turn,
// its record, log line, Thaw and notice. stillFrozen is for the log.
func (t *tick) applyThaws(thaws []thawing, stillFrozen int, sig resource.Signals) {
	now, st := t.in.Now, &t.st
	for _, th := range thaws {
		st.Thaws[th.f.Owner] = append(slices.DeleteFunc(slices.Clone(st.Thaws[th.f.Owner]), func(at time.Time) bool { return now.Sub(at) >= ThawWindow }), now)
		if !th.f.Undeclared {
			t.emit(Decision{Kind: Thawed, Thread: th.f.Owner, At: now})
		}
		if th.f.Undeclared {
			u := st.UndFroze[th.f.Owner]
			u.ThawedAt = now
			st.UndFroze[th.f.Owner] = u
		}
	}
	for _, th := range thaws {
		f := th.f
		reason, why := thawWords(th, now)
		kind, work := "job", "job"
		if f.Undeclared {
			kind, work = "undeclared work", "undeclared"
		}
		held := t.frozenFor(f, now) // read before the thaw: the cgroup may go with it
		t.record(resource.GuardEvent{At: now, Kind: "thaw", Work: work, Thread: f.Owner, Reason: why}, sig)
		t.log("guard: thawed %s thread=%s after=%s frozen=%s reason=%q %s still_frozen=%d", kind, f.Owner, now.Sub(f.At).Round(time.Second), held.Round(time.Second), reason, SignalsLine(sig), stillFrozen)
		t.emit(Decision{Kind: Thaw, Thread: f.Owner, Undeclared: f.Undeclared})
		if th.holding {
			d := map[string]any{"resumed": true, "frozen": frozenWords(held)}
			if f.Undeclared {
				d["work"] = true
			}
			t.notify(f.Owner, d)
		}
	}
}

// tellKept records and tells each freeze newly kept past FreezeMax.
// V0.guard-tidy (decision 0032 "What the log gives"): the owner's history
// shows the hold too.
func (t *tick) tellKept(pastMax []Frozen, sig resource.Signals) {
	for _, f := range pastMax {
		work := "job"
		if f.Undeclared {
			work = "undeclared"
		}
		t.record(resource.GuardEvent{At: t.in.Now, Kind: "kept", Work: work, Thread: f.Owner}, sig)
		t.notify(f.Owner, map[string]any{"waits": true, "work": f.Undeclared})
	}
}

// roomToThaw says whether f's work fits back above the reserve: what of it is
// out of RAM now (its memory at the freeze less the thread's memory now) comes
// back with the thaw (V0.sim-fixes (3)). Without a headroom, a budget or f's
// memory it fits.
func (t *tick) roomToThaw(f Frozen, sig resource.Signals) (bool, string) {
	if sig.Headroom == nil || sig.Memory == 0 || f.Mem == 0 {
		return true, ""
	}
	resident := t.in.View.Mem(f.Owner)
	back := float64(f.Mem - min(resident, f.Mem))
	room := (*sig.Headroom - sig.Reserve(t.in.Policy)) * float64(sig.Memory)
	if back <= room {
		return true, ""
	}
	return false, fmt.Sprintf("its %s out of RAM would come back, %s free above the reserve", resource.GB(back), resource.GB(max(0, room)))
}

// frozenFor is how long f was frozen (V0.guard-wake, decision 0036 E6): the
// cgroup's frozen_usec since the freeze where the kernel has it, else the
// wall time since the freeze.
func (t *tick) frozenFor(f Frozen, now time.Time) time.Duration {
	wall := now.Sub(f.At)
	if !f.HasUsec || f.Active != 0 { // taking turns: the parts thaw in turn
		return wall
	}
	u, ok := t.in.View.FrozenUsec(f.Owner, f.Undeclared)
	if !ok || u <= f.Usec {
		return wall
	}
	return time.Duration(u-f.Usec) * time.Microsecond
}
