package guard

import (
	"fmt"
	"slices"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// The freeze half of the guard's tick: when memory is short, what to freeze
// next and under which limits. The thaw and wake rules are in tick_thaw.go,
// undeclared work in tick_undeclared.go, the kill and rerun in tick_rerun.go.

// freezeGuard freezes undeclared work, else the slotted job that grew most
// (freezeVictim), while memory is short: one at first, one more each
// AddFreezeAfter that memory stays short, at most MaxFrozen (the running threads less one), never the oldest running job or a service.
// Each freeze thaws when its work or hold ended, after FreezeMax unless the
// stall is critical, or by the wake rule (wakeable).
//
// The steps run in this order, and each emits its decisions in turn: the
// order of the decisions is part of the tick's contract (Tick replays it).
func (t *tick) freezeGuard() {
	if !t.in.Can.Guard {
		return
	}
	// a fresh trigger is a critical stall (the
	// sampler says so too; this holds whatever the signals are).
	sig := t.in.Signals.Fresh(t.in.Trig, t.in.Now)
	// decision 0036 E2: no timed thaw into a critical stall,
	// the host's or the agents'. decision 0036 B, act
	// before oomd: either makes memory short, and so does the unit's stall
	// near oomd's limit; the host's alone used to.
	mem := memoryState(sig, t.in.Policy)
	frozen := slices.Clone(t.st.Frozen)
	clk := t.trackEpisode(sig, mem, frozen)
	keep, thaws, pastMax := t.judgeFreezes(frozen, sig, mem)
	keep, killed := t.rerunStuck(keep, sig)
	keep, thaws = t.wake(keep, thaws, frozen, sig, mem, clk)
	for i := range keep {
		keep[i] = t.nextTurn(keep[i])
	}
	t.st.Frozen = keep
	t.releaseGate(sig, mem.short, clk.fine, len(thaws))
	t.applyThaws(thaws, len(keep), sig)
	t.tellKept(pastMax, sig)
	if t.endBeforeOomd(sig) {
		return // the next tick sees what the kill freed
	}
	t.freezeMore(sig, mem, keep, len(thaws)+killed)
}

// wakeClock is what the wake rule reads of this tick's memory episode.
type wakeClock struct {
	capNow   uint64    // the wake cap (decision 0036 E3), 0 for none
	fine     bool      // memory is fine enough for the wake clock to run
	okSince  time.Time // since when memory is fine (zero: it is not)
	lastWake time.Time // the last wake before this tick
}

// trackEpisode moves the memory episode on by one tick: whether memory is
// short and since when, the wake cap, and the wake clock. It logs a new cap
// and records and logs memory going short or recovering.
func (t *tick) trackEpisode(sig resource.Signals, mem guardMemory, frozen []Frozen) wakeClock {
	now, st := t.in.Now, &t.st
	wasShort := st.Short
	st.Short = mem.short
	if mem.short && !wasShort {
		st.ShortSince = now
	}
	// decision 0036 E3: the cap is what the agents held when
	// the stall first went critical in this episode; the episode ends when
	// memory is not short and nothing is frozen.
	newCap := false
	if mem.critical && st.Cap == 0 && sig.AgentsMem > 0 {
		st.Cap, newCap = sig.AgentsMem, true
	}
	if !mem.short && len(frozen) == 0 {
		st.Cap = 0
	}
	// With a cap the wake waits for the stall alone (below elevated); without
	// one, also for the headroom (reserve + 5 %), as before.
	fine := wakeFine(mem, sig, t.in.Policy, st.Cap)
	switch {
	case !fine:
		st.OKSince = time.Time{}
	case st.OKSince.IsZero():
		st.OKSince = now
	}
	clk := wakeClock{capNow: st.Cap, fine: fine, okSince: st.OKSince, lastWake: st.LastWake}
	if newCap {
		t.log("guard: wake cap agents=%s: the agents' memory when the stall first went critical in this episode %s", resource.GB(float64(clk.capNow)), SignalsLine(sig))
	}
	if mem.short != wasShort {
		state := "recovered"
		if mem.short {
			state = "short"
		}
		t.record(resource.GuardEvent{At: now, Kind: state}, sig)
		t.log("guard: memory %s: %s flagged=%d held=%d running=%d frozen=%q", state, SignalsLine(sig), len(t.flags), len(t.in.Held), len(t.in.Running), FrozenOwners(frozen))
	}
	return clk
}

// freezeMore freezes one more piece of work when memory is short and
// stalls, nothing thawed or was killed on this tick, and the limits on
// freezes leave room: undeclared work first, then (on a fresh trigger) the
// work flagged at once, then a job.
func (t *tick) freezeMore(sig resource.Signals, mem guardMemory, keep []Frozen, thawedOrKilled int) {
	switch freezeGate(mem, Stalls(sig), thawedOrKilled) {
	case gateQuiet:
		return // a thaw or a kill this tick: the next tick sees what it did
	case gateNoStall:
		t.once("nostall", fmt.Sprintf("not freezing on the headroom alone: memory does not stall (%s); new heavy commands wait at the gate", SignalsLine(sig)))
		return
	}
	// V0.no-freeze-with-room: half the agents' memory is free, so their stall
	// is files read back or a job at its own limit. A freeze frees nothing they
	// need, and the owner's programs do not feel it. New jobs still wait.
	if sig.Roomy(t.in.Policy) && sig.DeskFine() {
		t.once("room", fmt.Sprintf("not freezing: half the agents' memory is free and the owner's programs do not wait for memory (%s); new heavy commands wait at the gate", SignalsLine(sig)))
		return
	}
	// With one thread running (n is 0) the freezes below say themselves why
	// they skip it.
	// near oomd's limit the next freeze does not wait
	// AddFreezeAfter; oomd kills after its duration (20 s), sooner than that.
	n := MaxFrozen(t.in.Held, t.flags)
	var lastFrozen time.Time
	if len(keep) > 0 {
		lastFrozen = keep[len(keep)-1].At
	}
	// only a freeze that holds memory fills a slot.
	// A frozen esbuild of 0.0 GB, or work taking turns (a part runs), frees
	// nothing, yet it used to stop the freeze of the thread that held 7 GB.
	if block, say := freezeRoom(len(keep), HoldingFreezes(keep), n, lastFrozen, t.in.Now, mem.nearOomd); block {
		if say {
			t.once("maxfrozen", fmt.Sprintf("not freezing more: %d frozen that hold memory, at most %d (threads with heavy work less one)", HoldingFreezes(keep), n))
		}
		return
	}
	admitted := len(t.in.Held) > 0
	// undeclared work goes first, as before, unless the
	// job to freeze is of a lower project rank.
	above := maxRank
	if r, ok := t.jobRank(); ok {
		above = r
	}
	if t.freezeUndeclared(sig, admitted, RunningHeavy(t.in.Held, t.flags, t.st.Frozen), above) {
		return
	}
	// the trigger fired within TriggerFresh.
	if sig.Triggered && t.in.Can.FlagNow && t.flagNow(sig, admitted) {
		return
	}
	t.freezeJob(sig)
}

// flagNow flags the work that grew most without waiting for the window
//
//	and freezes it as undeclared work; it reports
//
// whether it froze any. On 20 Nov the PSI trigger fired at 07:32:12 and the
// work was frozen at 07:33:01, as the desktop froze. Within TriggerFresh of
// the trigger the work that grew most is flagged now, not a window (45 s)
// later, and freezeUndeclared's rules (services, the share it holds,
// MaxFreezes, someone gains) decide as for any flag.
func (t *tick) flagNow(sig resource.Signals, admitted bool) bool {
	a := t.ask(Decision{Kind: FlagNow})
	if a.Thread == "" {
		return false
	}
	t.flags = a.Flags
	why := "the PSI trigger fired"
	if sig.Provider != "" && sig.Provider != "cgroups" {
		why = "memory stalled critically"
	}
	t.log("guard: flagged thread=%s without the window: %s %s ago %s", a.Thread, why, t.in.Now.Sub(t.in.Trig).Round(time.Second), SignalsLine(sig))
	// the early flag is heavy work too, and the only heavy
	// work that runs is still never frozen whole.
	return t.freezeUndeclared(sig, admitted, RunningHeavy(t.in.Held, t.flags, t.st.Frozen), maxRank)
}

// freezeJob freezes the job of the lowest rank that grew most, while two or
// more run: one job always runs, the oldest of the highest rank, unless
// undeclared work of a higher rank runs (jobKeeper).
func (t *tick) freezeJob(sig resource.Signals) {
	now, st, v := t.in.Now, &t.st, t.in.View
	running := t.runningHolds()
	keep, ok := t.jobKeeper(running)
	if !ok {
		return
	}
	victim, ok := t.freezeVictim(running, keep)
	if !ok {
		return
	}
	usec, hasUsec := v.FrozenUsec(victim.Owner, false)
	a := t.ask(Decision{Kind: Freeze, Thread: victim.Owner})
	if !a.OK {
		return
	}
	why := Why(sig, t.in.Policy)
	fj := Frozen{Owner: victim.Owner, Since: victim.Since.Format(time.RFC3339Nano), At: now, Usec: usec, HasUsec: hasUsec, Mem: a.Mem}
	fj.Class = v.Class(victim.Owner)
	fh := st.FrozeHolds[victim.Owner]
	if !fh.Since.Equal(victim.Since) {
		fh = FrozeHold{Since: victim.Since}
	}
	fh.N++
	st.FrozeHolds[victim.Owner] = fh
	// a short rerunnable job is killed instead: running it
	// again later costs less than holding its memory frozen.
	if entry := t.rerunEntry(fj); entry != "" {
		if wall, short := t.shortJob(victim.Owner); short && t.rerunKill(fj, entry, fmt.Sprintf("would be frozen; it runs %s", wall.Round(time.Second)), sig) {
			return
		}
	}
	st.Frozen = append(st.Frozen, fj)
	// the fields of `froze undeclared work` (decision 0032
	// "What the log gives for tuning"). freeze=n/max is this hold's n-th
	// freeze, of at most MaxThawsPerHour in the hour (the
	// thaw cap bounds it); its episode is the hold, its command its class.
	cmd, cores := fj.Class, 0.0
	if cmd == "" {
		cmd = "unknown command"
	}
	if victim.Need != nil {
		cores = victim.Need.CPU
	}
	t.log("guard: froze job thread=%s freeze=%d/%d episode_age=%s cmd=%q why=%q mem=%s cores=%.1f %s held=%d running=%d frozen_now=%d",
		victim.Owner, fh.N, MaxThawsPerHour, now.Sub(victim.Since).Round(time.Second), cmd, why, resource.GB(float64(fj.Mem)), cores, SignalsLine(sig), len(t.in.Held), len(t.in.Running), len(st.Frozen))
	t.record(resource.GuardEvent{At: now, Kind: "freeze", Work: "job", Thread: victim.Owner}, sig)
	t.notify(victim.Owner, map[string]any{"paused": why})
}

// cycled says thread was thawed MaxThawsPerHour times within ThawWindow: it is let run, not frozen a fourth time.
// not near oomd's limit. There oomd kills a whole thread,
// its agent with it, within its duration (20 s), and a fourth freeze costs a
// swap-in at most; the cap then yields, and the guard says so once.
func (t *tick) cycled(thread string) bool {
	n := 0
	for _, at := range t.st.Thaws[thread] {
		if t.in.Now.Sub(at) < ThawWindow {
			n++
		}
	}
	if n < MaxThawsPerHour {
		return false
	}
	if sig := t.in.Signals.Fresh(t.in.Trig, t.in.Now); sig.NearOomd() {
		t.once("cap-yields:"+thread, fmt.Sprintf("thread=%s may be frozen again though it was thawed %d times in the last %s: memory stalls near oomd's limit, where oomd kills all of it (%s)", thread, n, ThawWindow, SignalsLine(sig)))
		return false
	}
	return true
}

// freezeVictim is the job to freeze: of the holds not frozen now, the one of
// the lowest project rank, then the one whose memory grew
// most (freezing a job that uses none frees nothing and stops
// nothing), the newest of equals. decision 0036 E4, Buck2's
// "forward progress": never the keeper, which always runs, and never a
// service, nor a job whose memory lives elsewhere (View.Elsewhere: a nix
// client, whose builds run on under nix-daemon). The keeper is the oldest hold of the highest rank, or "" when
// undeclared work outranks every hold: then that work is what runs. A hold
// thawed before may be frozen again, up to the thaw cap (cycled).
func (t *tick) freezeVictim(held []resource.Holder, keep string) (resource.Holder, bool) {
	var best resource.Holder
	var bestGrew uint64
	var bestRank int
	found := false
	for _, h := range held {
		if h.Priority || h.Owner == keep || t.cycled(h.Owner) || t.in.View.Service(h.Owner) {
			continue
		}
		if t.in.View.Elsewhere(h.Owner) {
			t.once("elsewhere:"+h.Owner, fmt.Sprintf("not freezing thread=%s: its job is a client whose builds run outside Fyr's slice (nix-daemon); a freeze frees little and stalls them", h.Owner))
			continue
		}
		grew, r := t.in.View.Growth(h.Owner), t.rank(h.Owner)
		better := !found || r < bestRank ||
			(r == bestRank && (grew > bestGrew || (grew == bestGrew && h.Since.After(best.Since))))
		if better {
			best, bestGrew, bestRank, found = h, grew, r, true
		}
	}
	return best, found
}

// jobKeeper is the hold freezeJob never freezes, among the holds that run
// (running), and whether a job may be frozen at all: two or more holds run,
// or undeclared work that runs outranks every hold, and
// then no hold is the keeper.
func (t *tick) jobKeeper(running []resource.Holder) (string, bool) {
	keep := holdKeeper(running, t.rank)
	if keep == "" {
		return "", false
	}
	if top := keeper(RunningHeavy(t.in.Held, t.flags, t.st.Frozen), t.rank); top != "" && t.rank(top) > t.rank(keep) {
		return "", true
	}
	return keep, len(running) >= 2
}

// runningHolds are the holds whose job is not frozen now.
func (t *tick) runningHolds() []resource.Holder {
	var running []resource.Holder
	for _, h := range t.in.Held {
		if !IsFrozen(t.st.Frozen, h.Owner) {
			running = append(running, h)
		}
	}
	return running
}

// jobRank is the rank of the job freezeJob would freeze now, and whether
// there is one: undeclared work of a higher rank waits
// until it is frozen.
func (t *tick) jobRank() (int, bool) {
	running := t.runningHolds()
	keep, ok := t.jobKeeper(running)
	if !ok {
		return 0, false
	}
	v, ok := t.freezeVictim(running, keep)
	if !ok {
		return 0, false
	}
	return t.rank(v.Owner), true
}
