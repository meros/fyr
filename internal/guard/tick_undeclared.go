package guard

import (
	"fmt"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// freezeUndeclared freezes the newest flagged thread whose memory is over
// (V0.164 section 7), before any job that asked; not one already frozen
// (V0.multi-freeze: freezeGuard decides when another may be).
// Decision 0032 slice 1 changes two once-only rules of V0.164 that left a long
// episode unprotected: the work is frozen when anyone else would gain from it
// (an admitted job, another flagged thread, or any other thread that runs:
// its agent starts slowly or not at all in a thrashing cgroup), not only when
// a job or a second flag exists; and an episode is frozen again after a thaw,
// RefreezeAfter later and at most MaxFreezes times, so the freezes work as time
// slices of the long episode. It reports whether it froze one.
// V0.guard-priority: of the flagged threads, the lowest project rank first,
// then the newest; work ranked above `above` (the rank of the job the jobs'
// freeze would take) is left for after that job.
func (t *tick) freezeUndeclared(sig resource.Signals, admitted bool, heavy map[string]time.Time, above int) bool {
	if !t.in.Can.Undeclared {
		return false
	}
	now, st, v := t.in.Now, &t.st, t.in.View
	fl := t.flags
	if len(fl) == 0 {
		return false
	}
	others := func(thread string) int {
		n := 0
		for _, id := range t.in.Running {
			if id != thread {
				n++
			}
		}
		return n
	}
	var pick *resource.Undeclared
	var picked UndFreeze
	var skips [][2]string // key, line
	svc := map[string]bool{}
	held := map[string]uint64{}
	turnable := map[string]bool{} // two or more parts: one keeps running
	for _, f := range fl {
		svc[f.Thread] = v.Service(f.Thread)
		if f.MemOver {
			turnable[f.Thread] = len(v.Units(f.Thread)) >= 2
		}
		// V0.guard-tidy: what the episode's processes hold now. The kernel does
		// not move memory with a process, so a thread's flagged memory can be
		// charged where its work no longer is (cli/), and freezing the work
		// frees none of it.
		if f.MemOver {
			if m, ok := v.RootsMem(f.Thread); ok {
				held[f.Thread] = m + 1 // 0: not read
			}
		}
	}
	admittedNow := map[string]bool{}
	for _, h := range t.in.Held {
		admittedNow[h.Owner] = true
	}
	for i := range fl {
		f := &fl[i]
		if !f.MemOver || !v.Exists(f.Thread) || IsFrozen(st.Frozen, f.Thread) || t.rank(f.Thread) > above {
			continue
		}
		// V0.late-admission: work that holds a share now (admitted late, or
		// at the gate since the detector's last reading) is an admitted job:
		// the jobs' freeze decides it, never first as undeclared work.
		if admittedNow[f.Thread] {
			continue
		}
		if svc[f.Thread] {
			skips = append(skips, [2]string{f.Thread, fmt.Sprintf("not freezing thread=%s: its work is a service", f.Thread)})
			continue
		}
		if m := held[f.Thread]; m > 0 && float64(m-1) < WorkMemShare*float64(f.Mem) {
			skips = append(skips, [2]string{f.Thread, fmt.Sprintf("not freezing thread=%s: the work holds little of the thread's memory (its processes %s of %s)", f.Thread, resource.GB(float64(m-1)), resource.GB(float64(f.Mem)))})
			continue
		}
		if t.cycled(f.Thread) {
			skips = append(skips, [2]string{f.Thread, fmt.Sprintf("not freezing thread=%s: thawed %d times in the last %s, letting it run", f.Thread, MaxThawsPerHour, ThawWindow)})
			continue
		}
		prev := st.UndFroze[f.Thread]
		if prev.Episode.Equal(f.Since) {
			if prev.N >= MaxFreezes {
				skips = append(skips, [2]string{f.Thread, fmt.Sprintf("not freezing thread=%s: frozen %d times in this episode, letting it run", f.Thread, prev.N)})
				continue
			}
			if !prev.ThawedAt.IsZero() && now.Sub(prev.ThawedAt) < RefreezeAfter {
				continue // the slice has not run long enough yet; says nothing
			}
		}
		if !admitted && len(fl) < 2 && others(f.Thread) == 0 {
			skips = append(skips, [2]string{f.Thread, fmt.Sprintf("not freezing thread=%s: nobody else would gain (no job, no other flag, no other thread running)", f.Thread)})
			continue
		}
		// V0.sim-fixes (3): the last heavy work that runs is never frozen
		// whole (one always runs, decision 0029 section 4, Buck2's rule); work
		// of two or more parts takes turns, so one of its parts still runs. An
		// agent with no heavy work is no reason to stop all of it: the frozen
		// memory stayed charged, and only the 10 min thaw ran the work again.
		if !turnable[f.Thread] && len(heavy) < 2 {
			skips = append(skips, [2]string{f.Thread, fmt.Sprintf("not freezing thread=%s: its work is the only heavy work that runs; one always runs", f.Thread)})
			continue
		}
		if r := t.rank(f.Thread); pick == nil || r < t.rank(pick.Thread) || (r == t.rank(pick.Thread) && f.Since.After(pick.Since)) {
			pick, picked = f, prev
		}
	}
	for _, k := range skips {
		t.once("skip:"+k[0], k[1])
	}
	if pick == nil {
		return false
	}
	usec, hasUsec := v.FrozenUsec(pick.Thread, true)
	first, units, turns := t.startTurns(pick.Thread)
	if !turns && !t.ask(Decision{Kind: FreezeUndeclared, Thread: pick.Thread}).OK {
		t.once("skip:"+pick.Thread, fmt.Sprintf("could not freeze thread=%s: no process to move or the cgroup refused", pick.Thread))
		return false
	}
	why := Why(sig, t.in.Policy)
	n := 1
	if picked.Episode.Equal(pick.Since) {
		n = picked.N + 1
	}
	fj := Frozen{Owner: pick.Thread, At: now, Undeclared: true, Episode: pick.Since, Mem: pick.Mem, Usec: usec, HasUsec: hasUsec, Cmd: pick.Command}
	if turns {
		r := t.ask(Decision{Kind: ReadTurn, Thread: pick.Thread}) // read after the freeze
		fj.Active, fj.TurnAt, fj.Turn, fj.Faults = first.PID, now, TurnMin, r.Faults
		fj.Parts = map[int]uint64{}
		for _, u := range r.Units {
			if u.PID != first.PID {
				fj.Parts[u.PID] = u.RSS
			}
		}
	}
	st.Frozen = append(st.Frozen, fj)
	st.UndFroze[pick.Thread] = UndFreeze{Episode: pick.Since, N: n}
	if turns {
		t.log("guard: taking turns thread=%s units=%d first=%d cmd=%q mem=%s", pick.Thread, units, first.PID, first.Command, resource.GB(float64(first.RSS)))
	}
	cmd := pick.Command
	if cmd == "" {
		cmd = "unknown command"
	}
	t.log("guard: froze undeclared work thread=%s freeze=%d/%d episode_age=%s cmd=%q mem=%s cores=%.1f %s flagged=%d admitted=%t others_running=%d frozen_now=%d",
		pick.Thread, n, MaxFreezes, now.Sub(pick.Since).Round(time.Second), cmd, resource.GB(float64(pick.Mem)), pick.CPU, SignalsLine(sig), len(fl), admitted, others(pick.Thread), len(st.Frozen))
	t.record(resource.GuardEvent{At: now, Kind: "freeze", Work: "undeclared", Thread: pick.Thread, N: n}, sig)
	t.notify(pick.Thread, map[string]any{"paused": why, "work": cmd})
	return true
}
