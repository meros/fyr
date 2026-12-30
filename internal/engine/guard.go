package engine

import (
	"iter"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/lockwatch"
	"github.com/meros/fyr/internal/slots"
)

// Guard is the host's load guard: it admits heavy
// work and keeps the host's memory in bounds. It is the heavy gate
// (heavygate.go, heavyhold.go, heavyqueue.go), the memory guard
// (freezeguard.go, guardlog.go), the slots (slots.go), subagent admission
// (subagent_admission.go), late admission (latejoin.go) and reruns
// (rerun.go). internal/guard decides; the Guard gathers its inputs and
// applies its decisions through the host's mechanism (Mech) and
// the engine (guardHost).
//
// The engine holds it as an embedded pointer (Engine.Guard), so the host's
// wiring sets e.Mech and calls e.HeavyAdmit as before.
//
// Locks, in the order they may nest (an outer one is never taken while an
// inner one is held):
//
//  1. guardMu serializes the guard's tick (guardTick). Never taken under
//     engineMu or heavyMu.
//  2. engineMu is the engine's core lock (Engine.mu), shared, not the
//     guard's own. It guards the fields marked "under mu": they are read
//     in one step with the thread records (guardHost's...Locked methods),
//     and two locks taken in turn are how the #206 deadlock came about.
//  3. heavyMu guards the fields marked "under heavyMu". It is never held
//     while engineMu is taken, and engineMu is never held while it is
//     taken.
//  4. The slot pool's lock (Slots) may be taken under heavyMu (Take). The
//     pool calls its grant (OnGrant) outside its own lock; the grant takes
//     engineMu.
//
// Like every dependency group, Mech is called without
// engineMu.
type Guard struct {
	host     guardHost
	engineMu *lockwatch.Mutex // the engine's core lock (see above)
	kv       guard.KV         // the host's kv store: the guard's state that survives a restart

	// Slots is the host's pool of slots for heavy jobs; set it with
	// UseSlots. nil: the slot tools say there are none.
	Slots *slots.Pool
	// HeavyHoldCap: how long a held call waits before the gate falls back to
	// a deny; 0 is DefaultHeavyHoldCap.
	HeavyHoldCap time.Duration
	// SubagentLive says whether a subagent of the thread's process still runs
	// (the agent manager knows). Optional: without it
	// every subagent counts as ended.
	SubagentLive func(thread, agent string) bool
	// Logf overrides log.Printf for guard log lines when set (so tests can capture
	// logs per engine without mutating the global logger).
	Logf func(format string, args ...any)
	// Sleep is the sleep hold (sleephold.go, V0.sleep-hold).
	Sleep *SleepHold
	// Calm is the line of work that waits for a calm host (hostcalm.go); its
	// own lock.
	Calm *CalmLine
	// Mech is the host: its signals, the work on it, and the freeze, thaw and
	// kill. nil: this host can do none of it, and the guard does nothing.
	// Called without mu.
	Mech guard.Mechanism
	// SlotPolicy is the host's thresholds, as admission reads them.
	SlotPolicy resource.Policy
	// SlotAIMD adapts the pool's budget at each tick (decision 0029 S4); nil
	// keeps the full budget.
	SlotAIMD *guard.AIMD
	// What Fyr knows of the jobs and their classes (deps.go), called without mu.
	JobDeps
	ClassDeps

	slotIdle map[string]time.Time // under mu: held slots without a live run, since
	// the heavy commands that carry each thread's admission.
	heavyMu    sync.Mutex
	heavyCalls map[string]map[string]bool // under heavyMu: thread → its running foreground calls
	heavyBg    map[string]bool            // under heavyMu: thread → a job outlives its call
	heavyClass map[string]string          // under heavyMu: thread → its newest heavy class at the gate
	// heavyGranted: under heavyMu, thread → the class its hold (since) was
	// admitted for at the gate (a heavier one is admitted again).
	heavyGranted map[string]grantedClass
	// heavyLate: under heavyMu, thread → the Since of its hold taken for
	// work that already ran, flagged by the detector; a
	// later hold of the thread is not late.
	heavyLate map[string]time.Time
	// heldCalls: under heavyMu, thread → its tool calls held at the gate
	// until admitted.
	heldCalls map[string]map[*heldWait]bool
	// heldOwed: under heavyMu, the threads whose denied call kept its place
	// and is owed one wake (the cap, the owner's message).
	heldOwed map[string]bool
	// inGuard: the guard's tick runs; guardWakes (under heavyMu) are the
	// threads whose held calls it signals when it has stored its state.
	inGuard    atomic.Bool
	guardWakes map[string]bool
	// afterQueued: tests only, runs right after the gate's Acquire queued a
	// thread, before the gate looks at the queue.
	afterQueued func(thread string)
	// heavyOpen: the threads with a heavy foreground call open, published for
	// admission, which reads it under the pool's lock.
	heavyOpen atomic.Pointer[map[string]bool]
	// heavyOpenN: how many heavy foreground calls each thread has open, published like heavyOpen.
	heavyOpenN atomic.Pointer[map[string]int]
	// guardMu serializes guardTick so concurrent callers (periodic Tick and
	// GuardNow) cannot race on gs or inGuard. Never taken under
	// mu.
	guardMu sync.Mutex
	// gs is the memory guard's state between ticks (internal/guard
	// decides; the engine keeps it and applies the decisions), under mu.
	gs        guard.State
	jobThawed map[string]time.Time // under mu: owner → when the guard last thawed its job (its idle clock starts there)
	queuedAt  map[string]time.Time // under mu: when each waiting thread joined the queue
	// syncedWaiting: under mu, the pool's waiting list the last syncSlotQueue
	// applied to the records; the drift check holds the records to it.
	syncedWaiting map[string]bool
	slotOverTold  map[string]time.Time            // under mu: owner → the hold already told
	guardLast     map[string]guardLine            // under mu: the guard's log lines, to say a repeat once a minute
	guardTrig     time.Time                       // under mu: the PSI trigger's last firing
	guardEvents   []resource.GuardEvent           // under mu: the guard's last decisions, for the front
	projectOf     func(thread string) string      // the thread's project, for the queue's shares; takes no lock
	frozenJobs    atomic.Pointer[map[string]bool] // atomic: the threads whose job is frozen (JobFrozen)
	guardPub      atomic.Pointer[resource.Guard]  // atomic: the guard's view, published for readers without mu
	// decision 0036 E1: the threads whose new heavy command
	// the gate held while memory was short, each since when it waits.
	// the guard releases them one at a time;
	// gateReleased are the ones released whose command has not run again
	// yet (with the time they had waited from), gateRan when the last one
	// did. All under mu.
	gateHeld     map[string]gateTurn
	gateReleased map[string]gateTurn
	gateRan      time.Time
	gateSeq      uint64 // the last gateTurn.seq given
	// the owner's Run now, thread → the order of the presses
	// (the latest goes first), while it waits; heavyFrontSeq the last given.
	// Both under mu.
	heavyFront    map[string]uint64
	heavyFrontSeq uint64
	// heldBy is the subagent whose heavy command the
	// gate refused last on a thread (none: the thread's own agent); subWake
	// is the admission or recovery that waits for that subagent's next tool
	// call while it still runs. Both under mu.
	heldBy  map[string]subAgent
	subWake map[string]subWake
	// the threads whose killed job waits for its rerun
	// (thread → entry); the kills are gs.RerunKills.
	rerunWait map[string]string // under mu
}

// guardHost is what the Guard asks of the engine. *Engine implements it.
// The ...Locked methods read the thread records and are called with engineMu
// held; the others are called without it.
type guardHost interface {
	Now() time.Time
	// Apply runs an input through the engine's one path (apply.go).
	Apply(in core.Input) (any, error)
	threadLocked(id string) *core.Thread
	threadsLocked() iter.Seq2[string, *core.Thread]
	coldLocked() iter.Seq[string]
	known(id string) bool
	Thread(id string) (core.Thread, bool)
	Running() []string
	ProjectRank(thread string) int
	allFrozen() bool
	hostName() string
	checkInvariants()
	checkSlotQueueInvariant()
	invEvent(ev resource.GuardEvent, sig resource.Signals)
	invariantView() *resource.Invariants
}

// newGuard makes the engine's guard; e.mu is its core lock.
func newGuard(e *Engine) *Guard {
	g := &Guard{host: e, engineMu: &e.mu, projectOf: e.ranks.project, Sleep: newSleepHold(e), Calm: newCalmLine(e)}
	if e.st != nil {
		g.kv = e.st
	}
	return g
}

func (e *Engine) threadLocked(id string) *core.Thread { return e.threads[id] }

func (e *Engine) threadsLocked() iter.Seq2[string, *core.Thread] { return maps.All(e.threads) }

func (e *Engine) coldLocked() iter.Seq[string] { return maps.Keys(e.cold) }
