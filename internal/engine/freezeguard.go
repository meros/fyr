// The memory guard's tick as the engine runs it (V0.guard-tick): it gathers
// the inputs, runs guard.Tick, and applies its decisions through the host's
// controls, its own records and the notices.

package engine

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/heavy"
)

// guardTick runs the memory guard's tick on the pool's snapshot s: the
// freezes, thaws, wakes, kills and turns, then the memory notice. guard.Tick
// decides; the engine applies, outside e.mu.
func (e *Engine) guardTick(s resource.Snapshot) {
	e.load.guardMu.Lock()
	defer e.load.guardMu.Unlock()
	can := guard.Can{
		Guard:      e.SlotFreeze != nil && e.SlotThaw != nil && e.SlotSignals != nil,
		Undeclared: e.UndeclaredFreeze != nil && e.UndeclaredThaw != nil,
		FlagNow:    e.UndeclaredFlagNow != nil,
		Rerun:      e.RerunMatch != nil,
		Kill:       e.RerunMatch != nil && e.JobKill != nil,
		End:        e.JobKill != nil,
		Memory:     e.SlotSignals != nil && e.SlotGrowth != nil,
	}
	if !can.Guard && !can.Memory {
		return
	}
	now := e.Now()
	in := guard.Inputs{Now: now, Policy: e.SlotPolicy, Held: s.Held, Can: can, View: &guardView{e: e}}
	e.mu.Lock()
	in.GateHeld, in.GateRan = len(e.load.gateHeld), e.load.gateRan // V0.gate-release-paced
	e.mu.Unlock()
	in.GateNext = e.gateNext() // V0.gate-release-room
	if can.Guard {
		in.Signals = e.SlotSignals()
		in.Flags = e.flags()
		in.Running = e.Running()
	}
	e.mu.Lock()
	in.Trig = e.load.guardTrig
	st := e.load.gs
	e.mu.Unlock()
	e.load.inGuard.Store(true) // V0.heavy-hold-flake: held calls are signalled after the state is stored
	defer e.guardDone()
	next := guard.Run(in, st, func(d guard.Decision) guard.Answer { return e.applyGuard(d, now) })
	e.mu.Lock()
	e.load.gs = next
	e.mu.Unlock()
}

// applyGuard applies one of the guard's decisions and answers it.
func (e *Engine) applyGuard(d guard.Decision, now time.Time) guard.Answer {
	switch d.Kind {
	case guard.Log:
		if d.Key != "" {
			e.guardOnce(now, d.Key, d.Msg)
		} else {
			e.logf("%s", d.Msg)
		}
	case guard.Record:
		e.guardRecord(d.Event, d.Signals)
	case guard.Notify:
		e.slotNotice(d.Thread, d.Args)
	case guard.NotifyMemory:
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotMemory, Thread: d.Thread, Args: core.SlotMemoryArgs{Why: d.Why, Grew: d.Grew}}); err != nil {
			log.Printf("slot memory %s: %v", d.Thread, err)
		}
	case guard.Freeze:
		// V0.guard-refreeze: the memory is read before the freeze. The freeze
		// reclaims the frozen pages to swap (V0.guard-swap), so read after it
		// a 3 GB job read 0.4 GB, and the wake rule thawed it as fitting.
		var mem uint64
		if e.SlotMem != nil {
			mem = e.SlotMem(d.Thread)
		}
		a := guard.Answer{OK: e.SlotFreeze(d.Thread)}
		if a.OK {
			a.Mem = mem
		}
		return a
	case guard.FreezeUndeclared:
		return guard.Answer{OK: e.UndeclaredFreeze(d.Thread)}
	case guard.Thaw:
		if d.Undeclared {
			e.UndeclaredThaw(d.Thread)
		} else {
			e.SlotThaw(d.Thread)
		}
		// V0.freeze-visible: every thaw ends the record, also one the agent
		// is not told about (its processes are gone, the hold ended).
		e.setFrozen(d.Thread, d.Undeclared, "")
	case guard.Rotate:
		return guard.Answer{OK: e.UndeclaredRotate(d.Thread, d.Units, d.PID)}
	case guard.Kill:
		return guard.Answer{N: e.JobKill(d.Thread, d.Undeclared)}
	case guard.FlagNow:
		th := e.UndeclaredFlagNow()
		return guard.Answer{Thread: th, Flags: e.flags()}
	case guard.ReadSignals:
		return guard.Answer{Signals: e.SlotSignals()}
	case guard.ReadGrowth:
		g := map[string]uint64{}
		for _, th := range d.Threads {
			g[th] = e.SlotGrowth(th)
		}
		return guard.Answer{Growth: g}
	case guard.ReadTurn:
		return guard.Answer{Units: e.workUnits(d.Thread), Faults: e.majorFaults(d.Thread)}
	case guard.Raise:
		if e.RerunRaise != nil {
			e.RerunRaise(d.Thread)
		}
	case guard.Release:
		e.dropSlot(d.Thread)
	case guard.Thawed:
		e.mu.Lock()
		if e.load.jobThawed == nil {
			e.load.jobThawed = map[string]time.Time{}
		}
		e.load.jobThawed[d.Thread] = d.At
		e.mu.Unlock()
	case guard.RerunWait:
		e.mu.Lock()
		if e.load.rerunWait == nil {
			e.load.rerunWait = map[string]string{}
		}
		e.load.rerunWait[d.Thread] = d.Entry
		e.saveRerunWaitLocked()
		e.mu.Unlock()
	case guard.KeepKills:
		e.keepRerunKills(d.Kills)
	case guard.ReleaseGate:
		th, killed := e.releaseGate()
		if th == "" {
			return guard.Answer{}
		}
		e.setGateHold(th, "") // V0.gate-hold-visible: its turn came
		if !e.admitReleased(th) {
			return guard.Answer{} // V0.gate-pool-one-turn: the pool's grant wakes it
		}
		return guard.Answer{Threads: []string{th}, Killed: killed}
	case guard.HoldKilled:
		e.holdKilled(d.Thread, d.Entry)
	}
	return guard.Answer{}
}

// releaseGate takes the next thread off the gate's hold (V0.gate-release-paced):
// the one of the highest project priority (V0.project-priority), then the one
// that has waited longest. "" when none is held. killed is the job Fyr killed
// that put it there, "" when the gate held its command (V0.killed-job-wake).
func (e *Engine) releaseGate() (next, killed string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	next = e.nextGateLocked()
	if next == "" {
		return "", ""
	}
	if e.load.gateReleased == nil {
		e.load.gateReleased = map[string]gateTurn{}
	}
	turn := e.load.gateHeld[next]
	e.load.gateReleased[next] = turn
	delete(e.load.gateHeld, next)
	return next, turn.killed
}

// admitReleased takes the pool's admission for a thread the gate just
// released, when its command would queue there (V0.gate-pool-one-turn): a
// thread that holds none and whose command is not a learned one. On 1 Dec the
// release woke such threads, and their rerun was queued behind four others.
// Now the release puts the thread in the pool's queue, and the pool's grant is
// its one wake. false when it is queued: the gate does not wake it.
func (e *Engine) admitReleased(th string) bool {
	if e.Slots == nil || e.Slots.Off() {
		return true
	}
	if _, ok := e.Slots.Holding(th); ok {
		return true
	}
	e.mu.Lock()
	turn := e.load.gateReleased[th]
	class := turn.class
	_, rerun := e.load.rerunWait[th]
	t := e.threads[th]
	e.mu.Unlock()
	if class == "" || t == nil || (!rerun && e.HeavySoft != nil && e.HeavySoft(class)) {
		return true // a learned command never queues: its rerun runs or takes a free share
	}
	if turn.killed != "" && !rerun {
		// Undeclared work Fyr ended (V0.oomd-frozen-work): no class the pool
		// admits, and its rerun does not wait there; it is woken as before.
		return true
	}
	if turn.killed != "" && e.HeldCall(th) {
		// V0.killed-wake-held-call: another command waits in its call. The
		// release signals it, and it asks the pool itself; the pool's grant
		// would go to that call, so the release carries the killed job's wake.
		return true
	}
	held, _ := e.Slots.Acquire(th, heavy.KindOf(class))
	e.syncSlotQueue()
	e.checkSlotQueueInvariant() // V0.thread-invariants
	if !held {
		log.Printf("guard: the gate's release of thread=%s class=%q waits in the pool's queue", th, class)
		return false
	}
	e.mu.Lock()
	if !t.Running {
		e.load.slotIdle[th] = e.Now() // an admission its agent never uses goes back
	}
	e.mu.Unlock()
	return true
}

// gateTakesGrant joins the pool's grant to the gate's hold, so the grant is
// the thread's one wake or none (V0.gate-pool-one-turn). On 1 Dec a thread
// told "admitted now" ran the command within seconds, and the gate held it
// "(0 ahead)" while it released the threads it had held one at a time.
//
// While memory is short the gate holds every new heavy command, so the grant
// does not wake the thread: it goes on the gate's hold with its admission
// kept (a thread already held keeps its place), and the gate's release once
// memory has recovered is its one wake. Once memory is fine the grant is the
// gate's release for the thread: its rerun is not held behind the threads
// the gate still paces, and the gate does not wake it again. The pool
// admitted it into the room it has now, as it does any other grant.
// true: the gate holds it, do not wake it.
func (e *Engine) gateTakesGrant(thread, kind string) bool {
	e.load.heavyMu.Lock()
	class := e.load.heavyClass[thread]
	e.load.heavyMu.Unlock()
	if class == "" {
		class = kind
	}
	entry := e.rerunEntry(class) // V0.killed-wake-held-call: outside e.mu
	e.mu.Lock()
	turn, held := e.load.gateHeld[thread]
	if !e.load.gs.Short {
		owed := "" // V0.killed-wake-held-call
		if held && turn.killed != "" && !rerunOf(turn.killed, class, entry) {
			owed = turn.killed
		}
		turn.killed = ""
		if held || len(e.load.gateHeld) > 0 {
			if !held {
				if t, ok := e.load.gateReleased[thread]; ok {
					turn = t
				} else {
					e.load.gateSeq++
					turn = gateTurn{at: e.Now(), seq: e.load.gateSeq}
				}
			}
			if e.load.gateReleased == nil {
				e.load.gateReleased = map[string]gateTurn{}
			}
			e.load.gateReleased[thread] = turn
			delete(e.load.gateHeld, thread)
		}
		e.mu.Unlock()
		if held {
			e.setGateHold(thread, "") // V0.gate-hold-visible: its turn came
		}
		if owed != "" {
			// V0.killed-wake-held-call: the grant is for another command; the
			// job Fyr killed is still owed its wake, and memory has recovered.
			e.applySlotPause(thread, map[string]any{"retry": true, "rerun": owed})
		}
		return false
	}
	if e.load.gateHeld == nil {
		e.load.gateHeld = map[string]gateTurn{}
	}
	if !held {
		t, ok := e.load.gateReleased[thread]
		if !ok {
			e.load.gateSeq++
			t = gateTurn{at: e.Now(), seq: e.load.gateSeq}
		}
		t.class, t.killed = class, ""
		e.load.gateHeld[thread] = t
		delete(e.load.gateReleased, thread)
	}
	e.mu.Unlock()
	log.Printf("guard: the pool admitted thread=%s class=%q while memory is short and the gate holds it: it is woken when memory has recovered and its turn comes", thread, class)
	e.setGateHold(thread, fmt.Sprintf("memory is short on %s; the %s command runs when it recovers", e.hostName(), class))
	return true
}

// holdKilled puts thread on the gate's hold after Fyr killed its heavy job
// (V0.killed-job-wake). The kill told the agent to run the job again once
// memory has recovered, and it ends its turn on that; a killed job is in no
// queue, so nothing else would wake it, and the thread looked finished. Held
// here, it shows as waiting on the host, and the gate's release wakes it
// once, as for a command the gate held. A thread already held keeps its place.
func (e *Engine) holdKilled(thread, job string) {
	e.mu.Lock()
	if !e.known(thread) {
		e.mu.Unlock()
		return
	}
	if e.load.gateHeld == nil {
		e.load.gateHeld = map[string]gateTurn{}
	}
	if _, held := e.load.gateHeld[thread]; held {
		e.mu.Unlock()
		return
	}
	turn, released := e.load.gateReleased[thread]
	if !released {
		e.load.gateSeq++
		turn = gateTurn{at: e.Now(), seq: e.load.gateSeq}
	}
	delete(e.load.gateReleased, thread)
	turn.class, turn.killed = job, job
	e.load.gateHeld[thread] = turn
	e.mu.Unlock()
	e.setGateHold(thread, fmt.Sprintf("Fyr killed its heavy job (%s) to free memory on %s; it is told to run it again once memory has recovered", job, e.hostName()))
}

// nextGateLocked is the held thread the gate releases next, dropping the
// deleted ones. Under mu.
func (e *Engine) nextGateLocked() string {
	next := ""
	for th := range e.load.gateHeld {
		if !e.known(th) { // deleted: no agent to run it again
			delete(e.load.gateHeld, th)
			continue
		}
		if next == "" || e.gateBefore(th, next) {
			next = th
		}
	}
	return next
}

// gateNext is the memory the next held command is predicted to take, as
// admission predicts it (its class's learned peak, else the prior), 0 when
// none is held or no prediction is wired (V0.gate-release-room).
func (e *Engine) gateNext() uint64 {
	e.mu.Lock()
	th := e.nextGateLocked()
	class := e.load.gateHeld[th].class
	e.mu.Unlock()
	if th == "" || e.SlotClassNeed == nil {
		return 0
	}
	return e.SlotClassNeed(th, class).Mem
}

// gateTurn is a held thread's place at the gate: when it was first held, and
// the order it came in. Two holds can read the same clock (a coarse clock, or
// two calls between its ticks), and the one held first must still go first,
// not the one whose random thread id sorts first (V0.gate-order-arrival).
type gateTurn struct {
	at    time.Time
	seq   uint64
	class string // the held command's class (V0.gate-release-room)
	// killed is the job Fyr killed that put the thread here, "" when the
	// gate held a command (V0.killed-job-wake).
	killed string
}

// gateBefore says whether held thread a is released before held thread b:
// the owner's Run now (V0.heavy-queue), then the higher project priority
// (V0.project-priority), then the one that has waited longest, then the one
// held first. Under mu.
func (e *Engine) gateBefore(a, b string) bool {
	// V0.heavy-queue: the owner's Run now first, the latest press first.
	if fa, fb := e.load.heavyFront[a], e.load.heavyFront[b]; fa != fb {
		return fa > fb
	}
	if ra, rb := e.ProjectRank(a), e.ProjectRank(b); ra != rb {
		return ra > rb
	}
	ta, tb := e.load.gateHeld[a], e.load.gateHeld[b]
	if !ta.at.Equal(tb.at) {
		return ta.at.Before(tb.at)
	}
	return ta.seq < tb.seq
}

// keepRerunKills writes the rerunnable classes' kills of the last hour to the
// store (V0.survive-update).
func (e *Engine) keepRerunKills(kills map[string][]time.Time) {
	if e.st == nil {
		return
	}
	if len(kills) == 0 {
		e.st.SetKV(rerunKillsKey, "")
		return
	}
	if b, err := json.Marshal(kills); err == nil {
		e.st.SetKV(rerunKillsKey, string(b))
	}
}

// guardView answers guard.View from the engine's dependencies, each question
// once per tick: every call of guard.Tick in one tick reads the same answer.
type guardView struct {
	e    *Engine
	memo map[string]any
}

// once returns the answer to key, read with read the first time.
func once[T any](v *guardView, key string, read func() T) T {
	if a, ok := v.memo[key]; ok {
		return a.(T)
	}
	if v.memo == nil {
		v.memo = map[string]any{}
	}
	a := read()
	v.memo[key] = a
	return a
}

type usecRead struct {
	u  uint64
	ok bool
}

type wallRead struct {
	d  time.Duration
	ok bool
}

func (v *guardView) Growth(th string) uint64 {
	return once(v, "growth:"+th, func() uint64 {
		if v.e.SlotGrowth == nil {
			return 0
		}
		return v.e.SlotGrowth(th)
	})
}

func (v *guardView) Mem(th string) uint64 {
	return once(v, "mem:"+th, func() uint64 {
		if v.e.SlotMem == nil {
			return 0
		}
		return v.e.SlotMem(th)
	})
}

func (v *guardView) Service(th string) bool {
	return once(v, "service:"+th, func() bool { return v.e.GuardService != nil && v.e.GuardService(th) })
}

func (v *guardView) Empty(th string, undeclared bool) bool {
	if undeclared {
		return once(v, "uempty:"+th, func() bool { return v.e.UndeclaredEmpty != nil && v.e.UndeclaredEmpty(th) })
	}
	return once(v, "empty:"+th, func() bool { return v.e.SlotEmpty != nil && v.e.SlotEmpty(th) })
}

func (v *guardView) RootsMem(th string) (uint64, bool) {
	r := once(v, "roots:"+th, func() usecRead {
		if v.e.UndeclaredRootsMem == nil {
			return usecRead{}
		}
		m, ok := v.e.UndeclaredRootsMem(th)
		return usecRead{m, ok}
	})
	return r.u, r.ok
}

func (v *guardView) Units(th string) []resource.WorkUnit {
	return once(v, "units:"+th, func() []resource.WorkUnit { return v.e.workUnits(th) })
}

func (v *guardView) Faults(th string) uint64 {
	return once(v, "faults:"+th, func() uint64 { return v.e.majorFaults(th) })
}

func (v *guardView) FrozenUsec(th string, undeclared bool) (uint64, bool) {
	key := "usec:" + th
	if undeclared {
		key = "uusec:" + th
	}
	r := once(v, key, func() usecRead {
		if v.e.FrozenUsec == nil {
			return usecRead{}
		}
		u, ok := v.e.FrozenUsec(th, undeclared)
		return usecRead{u, ok}
	})
	return r.u, r.ok
}

func (v *guardView) Wall(th string) (time.Duration, bool) {
	r := once(v, "wall:"+th, func() wallRead {
		if v.e.RerunWall == nil {
			return wallRead{}
		}
		d, ok := v.e.RerunWall(th)
		return wallRead{d, ok}
	})
	return r.d, r.ok
}

func (v *guardView) Class(th string) string {
	return once(v, "class:"+th, func() string {
		v.e.load.heavyMu.Lock()
		defer v.e.load.heavyMu.Unlock()
		return v.e.load.heavyClass[th]
	})
}

func (v *guardView) Rerunnable(class, command string) string {
	if v.e.RerunMatch == nil || v.e.JobKill == nil {
		return ""
	}
	return once(v, "rerun:"+class+"\x00"+command, func() string { return v.e.RerunMatch(class, command) })
}

func (v *guardView) Exists(th string) bool {
	return once(v, "exists:"+th, func() bool {
		v.e.mu.Lock()
		defer v.e.mu.Unlock()
		return v.e.known(th)
	})
}

// Rank is the thread's project priority (V0.guard-priority). ProjectRank
// takes no lock.
func (v *guardView) Rank(th string) int { return v.e.ProjectRank(th) }

// setFrozen records on the thread that the guard froze its slotted job or its
// undeclared work (why), or thawed it ("").
func (e *Engine) setFrozen(thread string, undeclared bool, why string) {
	key := "job"
	if undeclared {
		key = "work"
	}
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindFrozen, Thread: thread, Args: core.FrozenArgs{Key: key, Why: why}}); err != nil {
		log.Printf("frozen %s: %v", thread, err)
	}
}

// slotNotice records a slot event for the thread's agent (decision 0029).
func (e *Engine) slotNotice(owner string, d map[string]any) {
	if k, _ := d["rerun"].(string); k != "" && d["retry"] == true {
		// V0.killed-wake-held-call: the release of a killed job's thread.
		// A call held meanwhile is another command: it runs now, and the
		// killed job is still owed its wake, to the agent the kill told.
		e.wakeHeld(owner)
		e.applySlotPause(owner, d)
		return
	}
	if d["retry"] == true && e.wakeHeld(owner) {
		return // V0.heavy-hold-in-call: the held call runs the command itself
	}
	if d["retry"] == true { // V0.subagent-admission: the held command's actor
		by, kept := e.routeToSubagent(owner, subWake{retry: true})
		if kept {
			return
		}
		if by.ID != "" {
			d = map[string]any{"retry": true, "agent": by.ID, "agentType": by.Type}
		}
	}
	e.applySlotPause(owner, d)
}

func (e *Engine) applySlotPause(owner string, d map[string]any) {
	if _, ok := d["paused"].(string); ok {
		// V0.freeze-visible: the row says the work is frozen, not running.
		e.setFrozen(owner, core.FreezeKey(d["work"]) == "work", fmt.Sprintf("memory is short on %s; it resumes when memory recovers", e.hostName()))
	}
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotPause, Thread: owner, Args: d}); err != nil {
		log.Printf("slot pause %s: %v", owner, err)
	}
}

// MemoryKilled tells thread's agent that a kill for memory hit its cgroup
// (V0.oom-group-job): the kernel or systemd-oomd ended its job/ or
// undeclared/ (group "job", "undeclared"), killed a process in its cli/, or
// oomd ended the agent and fyrd ended its work (group "cli", by "oomd",
// ended the processes fyrd killed). class and peak: the job's class and what
// it learned (bytes), reached its cgroup's memory.peak; 0 when unknown.
func (e *Engine) MemoryKilled(thread, group, by, class string, peak, reached uint64, ended int) {
	if _, ok := e.Thread(thread); !ok {
		return
	}
	d := map[string]any{"oom": group, "by": by, "work": group == "undeclared"}
	if class != "" {
		d["class"] = class
	}
	if peak > 0 {
		d["peak"] = resource.GB(float64(peak))
	}
	if reached > 0 {
		d["reached"] = resource.GB(float64(reached))
	}
	if ended > 0 {
		d["procs"] = float64(ended)
	}
	e.slotNotice(thread, d)
}
