package engine

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// HeavyCall is a heavy command at the gate hook (V0.209). ToolUse is its call;
// Background: the job outlives the call.
type HeavyCall struct {
	Thread, Class, ToolUse string
	Background             bool
	// Subagent: a subagent made the call; Agent and AgentType name it as the
	// hook input does. Its admission goes to its next tool call while it
	// runs, else to the thread's agent naming it (V0.subagent-admission).
	Subagent         bool
	Agent, AgentType string
}

// UseSlots gives the engine the host's pool of slots for heavy jobs
// (V0.86): the agent's slot tools, the notice when a queued slot is the
// thread's, and the release when its run ends.
func (g *Guard) UseSlots(p *slots.Pool) {
	g.engineMu.Lock()
	g.Slots = p
	g.slotIdle = map[string]time.Time{}
	g.gs.UndFroze = map[string]guard.UndFreeze{}
	g.guardLast = map[string]guardLine{}
	// V0.survive-update, V0.persist-rerun-state: Load read the rerun kills and
	// waits from the store before fyrd wires the pool, so they are kept here,
	// not made anew (a new map wiped them on every start); the holds already
	// told come back too.
	if g.rerunWait == nil {
		g.rerunWait = map[string]string{}
	}
	if g.gs.RerunKills == nil {
		g.gs.RerunKills = map[string][]time.Time{}
	}
	g.loadSlotOverToldLocked()
	g.engineMu.Unlock()
	g.heavyMu.Lock()
	g.heavyCalls, g.heavyBg, g.heavyClass = map[string]map[string]bool{}, map[string]bool{}, map[string]string{}
	g.heavyGranted = map[string]grantedClass{}
	g.publishOpenLocked()
	g.heavyMu.Unlock()
	p.OnGrant = g.slotGranted
	p.Rank = g.host.ProjectRank // V0.project-priority
	p.Fill()                    // a pool loaded from the store may have free slots for its queue
}

// slotGranted tells a queued thread's agent that the slot is its own.
func (g *Guard) slotGranted(owner, kind string) {
	g.engineMu.Lock()
	t := g.host.threadLocked(owner)
	if t != nil && !t.Running {
		g.slotIdle[owner] = g.host.Now()
	}
	g.engineMu.Unlock()
	if t == nil {
		return
	}
	if g.gateTakesGrant(owner, kind) { // V0.gate-pool-one-turn: before a held call is woken
		return
	}
	// V0.heavy-hold-in-call: a call held at the gate runs the command itself.
	if g.wakeHeld(owner) {
		return
	}
	// V0.subagent-admission: a running subagent that was refused the job
	// hears it at its next tool call; the thread's agent is not woken.
	by, kept := g.routeToSubagent(owner, subWake{kind: kind})
	if kept {
		return
	}
	if err := g.applySlotGranted(owner, core.SlotGrantedArgs{Kind: kind, Agent: by.ID, AgentType: by.Type}); err != nil {
		g.Slots.Release(owner)
	}
}

// slotRunEnded gives back the slot a thread held when its run ended; a
// place in the queue stays. V0.201: not while a background task may carry the
// job. An agent that starts `make check` in the background and ends its turn
// to wait lost its admission here, and the job it had asked for was then
// flagged as undeclared; sweepSlots gives the slot back when the task is done.
func (g *Guard) slotRunEnded(id string) {
	if g.Slots == nil {
		return
	}
	g.heavyMu.Lock()
	delete(g.heavyCalls, id) // a run that ended leaves no call to wait for
	g.publishOpenLocked()
	g.heavyMu.Unlock()
	g.engineMu.Lock()
	t := g.host.threadLocked(id)
	keep := t != nil && t.RunsAdmittedWork()
	g.engineMu.Unlock()
	if keep {
		return
	}
	if _, ok := g.Slots.Holding(id); ok {
		g.dropSlot(id)
	}
}

func (g *Guard) dropSlot(id string) bool {
	g.heavyMu.Lock()
	delete(g.heavyCalls, id)
	delete(g.heavyBg, id)
	delete(g.heavyGranted, id)
	delete(g.heavyLate, id)
	g.publishOpenLocked()
	g.heavyMu.Unlock()
	g.engineMu.Lock()
	delete(g.slotIdle, id)
	delete(g.jobThawed, id)
	exists := g.host.known(id) // V0.cold-threads-engine: a cold thread is not gone
	dropNotice := false
	if t := g.host.threadLocked(id); t != nil {
		dropNotice = t.Feed.HasEphemeralSlot()
	}
	g.engineMu.Unlock()
	if !exists {
		return g.Slots.Release(id) // gone: its place in the queue goes too
	}
	// V0.held-call-keeps-place: only the admission goes. A thread that also
	// waits in the queue (a held call that waits to grow, or one refused with
	// its place kept) keeps that place; on 11 Dec the sweep took it with the
	// admission, and nothing ever woke the thread.
	gave := g.Slots.Take(id)
	if gave && dropNotice {
		if _, err := g.host.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotReleased, Thread: id}); err != nil {
			log.Printf("slot released %s: %v", id, err)
		}
	}
	g.Slots.Fill()
	g.syncSlotQueue()
	return gave
}

// unqueueEnded takes a settled, archived or cold thread's job out of every
// place it waits in (V0.settled-leaves-queue). Its run was ended with the
// settle, so nobody is told; unsettled, the thread asks for the job again.
func (g *Guard) unqueueEnded(id string) {
	g.engineMu.Lock()
	delete(g.gateHeld, id)
	delete(g.gateReleased, id)
	if _, ok := g.rerunWait[id]; ok {
		delete(g.rerunWait, id)
		g.saveRerunWaitLocked()
	}
	delete(g.heavyFront, id)
	g.engineMu.Unlock()
	if g.Slots.Unqueue(id) {
		g.logf("slots: unqueued thread=%s: it is settled", id)
	}
}

// syncSlotQueue brings the threads' records in line with the pool's queue
// (V0.185): a Condition reads the record, and a thread leaves the queue by
// several paths. The tick calls it; so do the slot tools, for at once.
func (g *Guard) syncSlotQueue() {
	if g.Slots == nil {
		return
	}
	snap := g.Slots.Snapshot()
	queued := map[string]bool{}
	for _, h := range snap.Waiting {
		queued[h.Owner] = true
	}
	var moved []string
	var waits []string
	g.engineMu.Lock()
	// V0.load-tuning: how long a job waited, for tuning; the grant resets the
	// holder's Since, so the queue's start is kept here.
	if g.queuedAt == nil {
		g.queuedAt = map[string]time.Time{}
	}
	for _, h := range snap.Waiting {
		if _, ok := g.queuedAt[h.Owner]; !ok {
			g.queuedAt[h.Owner] = h.Since
		}
	}
	for id, at := range g.queuedAt {
		if queued[id] {
			continue
		}
		delete(g.queuedAt, id)
		line := fmt.Sprintf("slots: left the queue thread=%s waited=%s", id, g.host.Now().Sub(at).Round(time.Second))
		for _, h := range snap.Held {
			if h.Owner == id {
				line = fmt.Sprintf("slots: admitted thread=%s kind=%s waited=%s", id, h.Kind, h.Since.Sub(at).Round(time.Second))
			}
		}
		waits = append(waits, line)
	}
	for id, t := range g.host.threadsLocked() {
		if t.SlotQueued != queued[id] {
			moved = append(moved, id)
		}
	}
	g.engineMu.Unlock()
	for _, w := range waits {
		g.logf("%s", w)
	}
	for _, id := range moved {
		if _, err := g.host.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotQueued, Thread: id, Args: queued[id]}); err != nil {
			log.Printf("slot queue %s: %v", id, err)
		}
	}
	// V0.slot-queue-drift-race: recorded after the records are written, so
	// the drift check never holds a record to a list not yet applied.
	g.engineMu.Lock()
	g.syncedWaiting = queued
	g.engineMu.Unlock()
}

// sweepSlots gives back the slots of threads that are gone or held one for
// guard.SlotIdle without a live run (guard.Sweep decides); the tick calls it.
func (g *Guard) sweepSlots() {
	if g.Slots == nil {
		return
	}
	g.admitLate() // V0.late-admission: before the snapshot the guard's tick reads
	s := g.Slots.Snapshot()
	// V0.147: the tracker is asked before g.mu is taken. Asking it under
	// g.mu deadlocked fyrd on 17 Nov: the tracker's tick held its own lock
	// and asked the engine for a thread's project.
	active := map[string]time.Time{}
	for _, h := range s.Held {
		if g.SlotActive != nil && !h.Priority {
			at, ok := g.SlotActive(h.Owner)
			if !ok || at.Before(h.Since) {
				at = h.Since
			}
			active[h.Owner] = at
		}
	}
	calls, background := g.heavyWork()
	g.engineMu.Lock()
	in := guard.SweepIn{Now: g.host.Now(), Held: s.Held, Waiting: s.Waiting, Threads: map[string]guard.SweepThread{},
		Active: active, Calls: calls, Background: background, Frozen: g.gs.Frozen, Thawed: g.jobThawed, Idle: g.slotIdle}
	for id, t := range g.host.threadsLocked() {
		in.Threads[id] = guard.SweepThread{Running: t.Running, Admitted: t.RunsAdmittedWork(), Ended: t.Settle.At != nil || t.ArchivedAt != nil}
	}
	for id := range g.host.coldLocked() { // V0.cold-threads-engine: settled long ago, not gone
		if _, ok := in.Threads[id]; !ok {
			in.Threads[id] = guard.SweepThread{Ended: true}
		}
	}
	drop, idle := guard.Sweep(in)
	ended := guard.EndedWaiters(in)
	g.slotIdle = idle
	g.engineMu.Unlock()
	for _, id := range drop {
		g.dropSlot(id)
	}
	for _, id := range ended {
		g.unqueueEnded(id)
	}
	g.sweepSubWakes() // V0.subagent-admission
	g.syncSlotQueue()
	g.host.checkSlotQueueInvariant() // V0.thread-invariants
	g.heavierThanPredicted(s)
	g.guardTick(s)           // V0.guard-tick: the freezes, then the memory notice (V0.guard-tidy: after the freeze, which told its thread already)
	g.host.checkInvariants() // V0.load-invariants
	g.publishGuard(g.host.Now())
	g.adaptBudget(s)
	// Decision 0029 S2: the conditions change without a release.
	g.Slots.Fill()
}

// GuardNow runs the memory guard now, between ticks (V0.guard-wake,
// decision 0036 E5): fyrd calls it when the PSI trigger on the agents'
// memory stall fires. It must run on the goroutine that calls Tick.
func (g *Guard) GuardNow() {
	if g.Slots == nil {
		return
	}
	g.engineMu.Lock()
	g.guardTrig = g.host.Now()
	g.engineMu.Unlock()
	msg := "PSI trigger: the agents' memory stall crossed 200 ms in 2 s (critical); the guard runs now"
	if g.SlotSignals != nil {
		if p := g.SlotSignals().Provider; p != "" && p != "cgroups" {
			msg = "memory stall trigger: memory stalls critically; the guard runs now"
		}
	}
	g.guardOnce(g.host.Now(), "psi", msg)
	g.sweepSlots()
}

// heavyWork is what carries each admission now: the running foreground calls
// per thread, and the threads with a job that outlives its call.
func (g *Guard) heavyWork() (map[string]int, map[string]bool) {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	calls := make(map[string]int, len(g.heavyCalls))
	for th, c := range g.heavyCalls {
		calls[th] = len(c)
	}
	return calls, maps.Clone(g.heavyBg)
}

// heavierThanPredicted tells a holder once per hold that its job uses more
// of the budget than predicted (decision 0029 S3, guard.HeavierThanPredicted);
// nothing is stopped.
func (g *Guard) heavierThanPredicted(s resource.Snapshot) {
	if g.SlotOver == nil {
		return
	}
	g.engineMu.Lock()
	told := maps.Clone(g.slotOverTold)
	g.engineMu.Unlock()
	measure := func(owner string) guard.Over {
		class, live, pred, over := g.SlotOver(owner)
		return guard.Over{Class: class, Live: live, Predicted: pred, Over: over}
	}
	for _, n := range guard.HeavierThanPredicted(s.Held, told, measure) {
		g.engineMu.Lock()
		for _, h := range s.Held {
			if h.Owner == n.Thread {
				g.slotOverTold[h.Owner] = h.Since
			}
		}
		g.saveSlotOverToldLocked(s.Held)
		g.engineMu.Unlock()
		// V0.163: SlotOver answers in percent of the host.
		if _, err := g.host.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotOver, Thread: n.Thread, Args: core.SlotOverArgs{Class: n.Class, Live: n.Live, Predicted: n.Predicted}}); err != nil {
			log.Printf("slot over %s: %v", n.Thread, err)
		}
	}
}

// adaptBudget steps the budget controller and sets the pool's budget
// (decision 0029 S4, guard.Budget), outside g.engineMu.
func (g *Guard) adaptBudget(s resource.Snapshot) {
	if g.SlotAIMD == nil || g.SlotSignals == nil {
		return
	}
	sig := g.SlotSignals()
	m := guard.Budget(g.SlotAIMD, guard.BudgetIn{Now: g.host.Now(), Snapshot: s, Old: g.Slots.Budget(), LastGrant: g.Slots.LastGrant(), Signals: sig})
	if m.Log != "" { // V0.load-tuning: the budget's moves can be read back
		g.logf("%s", m.Log)
	}
	if m.Set {
		g.Slots.SetBudget(m.F, m.Why)
	}
}

// slotOverToldKey keeps the holds already told they are heavier than
// predicted (V0.survive-update), so a restart does not tell one again.
const slotOverToldKey = "engine.slotOverTold"

func (g *Guard) loadSlotOverToldLocked() {
	g.slotOverTold = map[string]time.Time{}
	if g.kv == nil {
		return
	}
	if raw, _ := g.kv.GetKV(slotOverToldKey); raw != "" {
		json.Unmarshal([]byte(raw), &g.slotOverTold)
	}
}

// saveSlotOverToldLocked writes the told holds that still hold a slot: an
// entry ends with its hold, so a hold that ended is dropped here.
func (g *Guard) saveSlotOverToldLocked(held []resource.Holder) {
	if g.kv == nil {
		return
	}
	live := map[string]time.Time{}
	for _, h := range held {
		live[h.Owner] = h.Since
	}
	out := map[string]time.Time{}
	for owner, since := range g.slotOverTold {
		if s, ok := live[owner]; ok && s.Equal(since) {
			out[owner] = since
		} else {
			delete(g.slotOverTold, owner)
		}
	}
	if len(out) == 0 {
		g.kv.SetKV(slotOverToldKey, "")
		return
	}
	if b, err := json.Marshal(out); err == nil {
		g.kv.SetKV(slotOverToldKey, string(b))
	}
}
