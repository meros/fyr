package engine

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/heavy"
)

// HeavyGate answers the gate hook for a Bash command (V0.209): it admits a
// heavy command by itself, so neither the agent nor the owner manages anything.
// "" lets the command run; else the host has no room, the thread now waits in
// the queue, and the reason says so. A learned command never waits: its pattern
// is a best guess, so it takes a free share or simply runs.
func (g *Guard) HeavyGate(c HeavyCall) string {
	r, _ := g.heavyGate(c)
	return r
}

// heavyGate is HeavyGate, and why it refused in a few words, for the line the
// agent gets when the command runs after a wait (V0.heavy-hold-in-call).
func (g *Guard) heavyGate(c HeavyCall) (string, string) {
	return g.heavyGateTry(c, 2)
}

// heavyGateTry is heavyGate; again is how many more times it may ask once
// more when the pool granted the thread between its refusal and the look at
// the queue (V0.heavy-hold-flake).
func (g *Guard) heavyGateTry(c HeavyCall, again int) (string, string) {
	if c.Class == "" || g.Slots == nil || g.Slots.Off() {
		return "", ""
	}
	soft := g.HeavySoft != nil && g.HeavySoft(c.Class)
	g.heavyMu.Lock()
	g.heavyClass[c.Thread] = c.Class
	g.heavyMu.Unlock()
	// V0.rerun-classes: a job Fyr killed to free memory is admitted again,
	// never just run, so its rerun waits until memory is fine and it fits.
	g.engineMu.Lock()
	entry, rerun := g.rerunWait[c.Thread]
	g.engineMu.Unlock()
	if rerun {
		soft = false
	}
	if r, why := g.gateHold(c, soft, rerun); r != "" {
		return r, why
	}
	g.engineMu.Lock()
	_, stillGateHeld := g.gateHeld[c.Thread]
	g.engineMu.Unlock()
	if !stillGateHeld {
		g.setGateHold(c.Thread, "") // V0.gate-hold-visible: not held now
	}
	kind := heavy.KindOf(c.Class)
	// The admission is taken outside heavyMu (a grant calls into the engine)
	// and then checked under it: the thread's last call may just have ended.
	waitsToGrow := false // V0.freeze-controller: a concurrent run that found no room waits, learned or not
	queued := false      // Acquire put the thread in the pool's queue (V0.heavy-gate-queued-race)
	for range 3 {
		held, fresh := false, false
		if h, ok := g.Slots.Holding(c.Thread); ok {
			held = true
			// V0.admission-tidy: a heavier command than the hold was admitted
			// for is admitted again for the difference (a learned one never
			// waits); a cheaper one runs.
			// V0.freeze-controller: another heavy command beside one that runs
			// asks for room for both, as a heavier one does. A learned
			// command asks too: it never waits when the thread holds nothing,
			// but a second one at once, with the first still running, is
			// what filled the host on 26 Nov.
			more := g.HeavyOpenCalls(c.Thread) >= 1 && !g.callOpen(c) && !g.cheaperThanHold(c, h)
			if !h.Priority && (more || (!soft && g.heavier(c, h))) {
				held, _ = g.Slots.GrowFor(c.Thread, kind, g.HeavyOpenCalls(c.Thread)+1)
				waitsToGrow = waitsToGrow || (!held && more)
				g.syncSlotQueue()
				g.host.checkSlotQueueInvariant() // V0.thread-invariants
				if held {
					g.heavyMu.Lock()
					g.heavyGranted[c.Thread] = grantedClass{c.Class, h.Since}
					g.heavyMu.Unlock()
				}
			}
		} else if soft {
			held = g.Slots.TryAcquire(c.Thread, kind)
			fresh = held
		} else {
			held, _ = g.Slots.Acquire(c.Thread, kind)
			fresh = held
			queued = !held
			g.syncSlotQueue()
			g.host.checkSlotQueueInvariant() // V0.thread-invariants
			if queued && g.afterQueued != nil {
				g.afterQueued(c.Thread)
			}
		}
		if !held {
			break
		}
		if fresh {
			g.noteGrant(c)
		}
		if g.trackHeavy(c) {
			g.noteAdmitted(c) // V0.subagent-admission
			if rerun {
				g.engineMu.Lock()
				if _, ok := g.rerunWait[c.Thread]; ok {
					delete(g.rerunWait, c.Thread)
					g.saveRerunWaitLocked()
				}
				g.engineMu.Unlock()
				g.logf("guard: rerun admitted thread=%s class=%q", c.Thread, entry)
			}
			return "", ""
		}
	}
	if soft && !waitsToGrow {
		return "", ""
	}
	s := g.Slots.Snapshot()
	for i, w := range s.Waiting {
		if w.Owner == c.Thread {
			if g.HeavyRefused != nil {
				g.HeavyRefused(c.Class) // an added pattern counts its refusals
			}
			waiting := ""
			if i == 0 && s.Why != "" {
				waiting = " Waiting: " + s.Why + "."
			}
			head := fmt.Sprintf("Heavy job (%s): %s has no room for it yet, so it is queued (%d ahead; it needs %s).%s Do not work around this.", c.Class, g.host.hostName(), i, strings.TrimPrefix(jobShare(s, w.Owner), "≈ "), waiting)
			g.noteRefused(c) // V0.subagent-admission
			why := queuedWhy(rerun)
			if c.Subagent {
				// A subagent cannot wait for a message: on 2026-11-19 one
				// sent the same queued check four times. V0.subagent-admission:
				// the admission reaches it at its next tool call while it runs.
				return head + subagentWait("it is admitted", "queued"), why
			}
			return head + " Fyr tells you in a [Fyr] message when it is admitted; run the command again then. Do other work meanwhile or end your turn.", why
		}
	}
	// V0.heavy-hold-flake: the pool granted the thread between the refusal
	// and the look at the queue (another call's end filled the slot). The
	// grant is this call's: note it and admit the command through the
	// tracked path, so its end gives the share back. Without this the
	// command ran untracked.
	_, holds := g.Slots.Holding(c.Thread)
	if holds && again > 0 {
		g.noteGrant(c)
		r, why := g.heavyGateTry(c, again-1)
		if r == "" && queued {
			// It waited in the queue, however briefly: a held call's answer
			// says why (V0.heavy-gate-queued-race).
			why = queuedWhy(rerun)
		}
		return r, why
	}
	if queued && !holds {
		// V0.heavy-gate-queued-race: Acquire queued the thread, and before
		// the look at the queue the owner's cancel (HeavyCancel) or the
		// process's end (leaveQueue) took it out again. The command must not
		// run. A held call then gets that cancel's own deny from its wait.
		g.noteRefused(c) // V0.subagent-admission
		return fmt.Sprintf("Heavy job (%s): it left Fyr's heavy-job queue before it was admitted (cancelled, or its process ended); it did not run. Run it again when you need it.", c.Class), queuedWhy(rerun)
	}
	return "", "" // neither held nor queued: the pool changed under us, let it run
}

// queuedWhy is why a command waited in the pool's queue, for the line the
// agent gets when it runs after the wait (V0.heavy-hold-in-call).
func queuedWhy(rerun bool) string {
	if rerun {
		return "it reruns a job Fyr killed for memory"
	}
	return "the host had no room for it"
}

// cheaperThanHold says c is another command whose class needs no more than the
// class h was admitted for, in both resources: it runs free beside it
// (V0.admission-tidy). The same class is not cheaper: a second run of it at
// once is another need (V0.freeze-controller).
func (g *Guard) cheaperThanHold(c HeavyCall, h resource.Holder) bool {
	g.heavyMu.Lock()
	gr, ok := g.heavyGranted[c.Thread]
	g.heavyMu.Unlock()
	if !ok || !gr.since.Equal(h.Since) || gr.class == c.Class || g.SlotClassNeed == nil {
		return false
	}
	was, now := g.SlotClassNeed(c.Thread, gr.class), g.SlotClassNeed(c.Thread, c.Class)
	return now.CPU <= was.CPU+1e-9 && now.Mem <= was.Mem
}

// callOpen says c's tool call is already counted open (the gate is asked again
// for a command it held).
func (g *Guard) callOpen(c HeavyCall) bool {
	if c.ToolUse == "" {
		return false
	}
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	return g.heavyCalls[c.Thread][c.ToolUse]
}

// grantedClass is the class a hold (its Since) was admitted for at the gate.
type grantedClass struct {
	class string
	since time.Time
}

// heavier says c's class needs more of the host, in either resource, than the
// class h was admitted for (V0.admission-tidy). A hold the gate did not grant
// (a queued grant, slot_acquire) is taken as granted for c's class.
func (g *Guard) heavier(c HeavyCall, h resource.Holder) bool {
	g.heavyMu.Lock()
	if g.heavyGranted == nil {
		g.heavyGranted = map[string]grantedClass{}
	}
	gr, ok := g.heavyGranted[c.Thread]
	if !ok || !gr.since.Equal(h.Since) || g.SlotClassNeed == nil {
		g.heavyGranted[c.Thread] = grantedClass{c.Class, h.Since}
		g.heavyMu.Unlock()
		return false
	}
	g.heavyMu.Unlock()
	if gr.class == c.Class {
		return false
	}
	was, now := g.SlotClassNeed(c.Thread, gr.class), g.SlotClassNeed(c.Thread, c.Class)
	return now.CPU > was.CPU+1e-9 || now.Mem > was.Mem
}

// noteGrant notes the class a new hold was admitted for and takes the job's
// baseline before the command runs (V0.admission-tidy).
func (g *Guard) noteGrant(c HeavyCall) {
	if h, ok := g.Slots.Holding(c.Thread); ok {
		g.heavyMu.Lock()
		if g.heavyGranted == nil {
			g.heavyGranted = map[string]grantedClass{}
		}
		g.heavyGranted[c.Thread] = grantedClass{c.Class, h.Since}
		delete(g.heavyLate, c.Thread)
		g.heavyMu.Unlock()
	}
	if g.SlotBaseline != nil {
		g.SlotBaseline(c.Thread)
	}
}

// gateHold holds a newly matched heavy command while the memory guard says
// memory is short (V0.guard-wake, decision 0036 E1): a command that has not
// started has no timer running, so holding it costs less than freezing a job
// that runs. The pool already queues a thread that holds no admission (memory
// short holds every job); this holds the rest: a thread that already holds
// one, and a learned command, which never queues. The thread is told when
// memory has recovered. "" lets the gate go on.
//
// V0.gate-release-paced: after memory recovers the guard releases the held
// threads one at a time. Until the gate's hold is empty a new command of such
// a thread waits its turn behind them, and a released thread's next command
// runs (it is marked as run, which paces the next release).
func (g *Guard) gateHold(c HeavyCall, soft, rerun bool) (string, string) {
	entry := g.rerunEntry(c.Class) // V0.killed-wake-held-call: outside g.mu
	g.engineMu.Lock()
	short := g.gs.Short
	trig := g.guardTrig
	since, released := g.gateReleased[c.Thread]
	_, waiting := g.gateHeld[c.Thread]
	draining := len(g.gateHeld) > 0 && !released
	g.engineMu.Unlock()
	if !short && !draining {
		if released {
			g.engineMu.Lock()
			delete(g.gateReleased, c.Thread)
			g.gateRan = g.host.Now()
			g.engineMu.Unlock()
		}
		return "", ""
	}
	h, holds := g.Slots.Holding(c.Thread)
	tiny := !rerun && g.SlotClassTiny != nil && g.SlotClassTiny(c.Thread, c.Class)
	extreme := false
	if short && tiny && g.SlotSignals != nil {
		extreme = guard.InstantBlocked(g.SlotSignals().Fresh(trig, g.host.Now()), g.SlotPolicy)
	}
	if !guard.GateHolds(guard.GateIn{Short: short, Draining: draining, Holds: holds, Priority: h.Priority, Soft: soft, Tiny: tiny, Extreme: extreme}) {
		// V0.killed-job-wake: the rerun of a killed job goes on to the pool,
		// which queues it and says when it is admitted, or runs it; the
		// gate's hold no longer owes it a wake-up.
		// V0.killed-wake-held-call: only the killed job's own rerun; another
		// heavy command leaves the wake owed.
		g.engineMu.Lock()
		if t, ok := g.gateHeld[c.Thread]; ok && t.killed != "" && rerunOf(t.killed, c.Class, entry) {
			delete(g.gateHeld, c.Thread)
		}
		g.engineMu.Unlock()
		return "", ""
	}
	g.engineMu.Lock()
	if g.gateHeld == nil {
		g.gateHeld = map[string]gateTurn{}
	}
	if t, ok := g.gateHeld[c.Thread]; ok && t.killed != "" {
		// V0.killed-job-wake: the gate holds a command of a killed job's
		// thread now. Its release names the held command; when that is the
		// killed job's rerun, it is owed no other wake. Another command
		// (V0.killed-wake-held-call) leaves the killed job's wake owed: on
		// 3 Dec the release ran the other command and the wake was lost.
		t.class = c.Class
		if rerunOf(t.killed, c.Class, entry) {
			t.killed = ""
		}
		g.gateHeld[c.Thread] = t
	}
	if !waiting {
		if !released {
			g.gateSeq++
			since = gateTurn{at: g.host.Now(), seq: g.gateSeq}
		}
		since.class = c.Class
		g.gateHeld[c.Thread] = since // a released thread held again keeps its place
	}
	delete(g.gateReleased, c.Thread)
	ahead := 0
	for th := range g.gateHeld {
		if th != c.Thread && g.gateBefore(th, c.Thread) {
			ahead++
		}
	}
	g.engineMu.Unlock()
	if !short {
		g.guardOnce(g.host.Now(), "gate:"+c.Thread, fmt.Sprintf("held at the gate thread=%s class=%q admitted=%t learned=%t: memory recovered, and the held commands run one at a time (%d ahead)", c.Thread, c.Class, holds, soft, ahead))
		g.setGateHold(c.Thread, fmt.Sprintf("memory recovered on %s; the held heavy commands run one at a time, and the %s command waits its turn", g.host.hostName(), c.Class))
		head := fmt.Sprintf("Heavy job (%s): memory has just recovered on %s, and Fyr lets the heavy commands it held run one at a time, so they do not fill it again (%d ahead). It did not run. Do not work around this.", c.Class, g.host.hostName(), ahead)
		g.noteRefused(c) // V0.subagent-admission
		why := "memory had just recovered, and the held commands start one at a time"
		if c.Subagent {
			return head + subagentWait("its turn comes", "held"), why
		}
		return head + " Fyr tells you in a [Fyr] message when it is its turn; run the command again then. Do other work meanwhile or end your turn.", why
	}
	g.guardOnce(g.host.Now(), "gate:"+c.Thread, fmt.Sprintf("held at the gate thread=%s class=%q admitted=%t learned=%t: memory is short; a new heavy command waits before a running one is frozen", c.Thread, c.Class, holds, soft))
	g.setGateHold(c.Thread, fmt.Sprintf("memory is short on %s; the %s command runs when it recovers", g.host.hostName(), c.Class))
	head := fmt.Sprintf("Heavy job (%s): memory is short on %s, so Fyr holds new heavy commands until it recovers instead of pausing ones that run. It did not run. Do not work around this.", c.Class, g.host.hostName())
	g.noteRefused(c) // V0.subagent-admission
	why := "memory was short"
	if c.Subagent {
		return head + subagentWait("memory has recovered", "held"), why
	}
	return head + " Fyr tells you in a [Fyr] message when memory has recovered; run the command again then. Do other work meanwhile or end your turn.", why
}

// rerunEntry is the rerunnable entry class matches, "" for none; read
// outside g.mu (RerunMatch is a dependency).
func (g *Guard) rerunEntry(class string) string {
	if g.RerunMatch == nil || class == "" {
		return ""
	}
	return g.RerunMatch(class, "")
}

// rerunOf says whether a heavy command of class, whose rerunnable entry is
// entry (rerunEntry), is the rerun of killed, the job Fyr killed
// (V0.killed-wake-held-call): the same class, the rerunnable class it
// matches, or a killed command line that runs it ("cd x && yarn check" is
// the rerun of class "yarn check"; a class with no space, such as "d=", is
// too short to tell).
func rerunOf(killed, class, entry string) bool {
	if killed == "" || class == "" {
		return false
	}
	if killed == class || (entry != "" && entry == killed) {
		return true
	}
	return strings.Contains(class, " ") && strings.Contains(killed, class)
}

// subagentWait is the end of a subagent's refusal (V0.subagent-admission):
// when the command may run, Fyr says so in the result of the subagent's next
// tool call, and if it ends first, the main session is told, naming it.
func subagentWait(when, state string) string {
	return " You are a subagent: no message can wake you. If " + when + " while you still run, Fyr says so in the result of your next tool call; run the command again then. Do not run it again before that, and do not wait or poll for it: do the rest of your work, and if that ends first, say in your report that it is " + state + " and did not run, and hand back. Fyr then tells the main session, naming you."
}

// trackHeavy notes what carries the thread's admission; false when the
// admission is gone by now.
func (g *Guard) trackHeavy(c HeavyCall) bool {
	g.heavyMu.Lock()
	defer g.heavyMu.Unlock()
	if _, ok := g.Slots.Holding(c.Thread); !ok {
		return false
	}
	if c.Background || c.ToolUse == "" {
		g.heavyBg[c.Thread] = true // only its CPU can say when it ends
		return true
	}
	if g.heavyCalls[c.Thread] == nil {
		g.heavyCalls[c.Thread] = map[string]bool{}
	}
	g.heavyCalls[c.Thread][c.ToolUse] = true
	g.publishOpenLocked()
	return true
}

// publishOpenLocked publishes the threads with a heavy call open; call it
// with heavyMu held after heavyCalls changed.
func (g *Guard) publishOpenLocked() {
	open := make(map[string]bool, len(g.heavyCalls))
	n := make(map[string]int, len(g.heavyCalls))
	for th, c := range g.heavyCalls {
		if len(c) > 0 {
			open[th] = true
			n[th] = len(c)
		}
	}
	g.heavyOpen.Store(&open)
	g.heavyOpenN.Store(&n)
}

// HeavyOpen says thread has a heavy foreground call open. It takes no lock:
// admission asks it under the pool's lock (V0.admission-tidy).
func (g *Guard) HeavyOpen(thread string) bool {
	m := g.heavyOpen.Load()
	return m != nil && (*m)[thread]
}

// HeavyOpenCalls is how many heavy foreground calls thread has open. It takes
// no lock, like HeavyOpen: admission asks it under the pool's lock.
func (g *Guard) HeavyOpenCalls(thread string) int {
	m := g.heavyOpenN.Load()
	if m == nil {
		return 0
	}
	return (*m)[thread]
}

// HeavyDone hears that a tool call ended (V0.209). When it was the last heavy
// command carrying the thread's admission, the share goes back at once.
func (g *Guard) HeavyDone(thread, toolUse string) {
	if g.Slots == nil {
		return
	}
	g.heavyMu.Lock()
	calls := g.heavyCalls[thread]
	if !calls[toolUse] {
		g.heavyMu.Unlock()
		return
	}
	delete(calls, toolUse)
	gave := false
	g.publishOpenLocked() // V0.freeze-controller: the count changes with every call that ends, not only the last
	if len(calls) == 0 {
		delete(g.heavyCalls, thread)
		g.publishOpenLocked()
		if !g.heavyBg[thread] {
			if h, ok := g.Slots.Holding(thread); ok && !h.Priority {
				gave = g.Slots.Take(thread) // under heavyMu, so no new call slips in
			}
		}
	}
	g.heavyMu.Unlock()
	if !gave {
		return
	}
	g.engineMu.Lock()
	delete(g.slotIdle, thread)
	dropMem := false
	if t := g.host.threadLocked(thread); t != nil {
		dropMem = t.Feed.HasSlotMemory()
	}
	g.engineMu.Unlock()
	if dropMem {
		if _, err := g.host.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotReleased, Thread: thread, Args: core.SlotReleasedArgs{MemoryOnly: true}}); err != nil {
			log.Printf("slot released %s: %v", thread, err)
		}
	}
	g.Slots.Fill()
	g.syncSlotQueue()
	g.host.checkSlotQueueInvariant() // V0.thread-invariants
}

// setGateHold records on the thread that the gate holds its heavy command
// back ("" ends it), so the list shows it as waiting and why
// (V0.gate-hold-visible). The pool's queue does not hold such a thread.
func (g *Guard) setGateHold(thread, why string) {
	if _, err := g.host.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindGateHold, Thread: thread, Args: core.GateHoldArgs{Why: why}}); err != nil {
		log.Printf("gate hold %s: %v", thread, err)
	}
}
