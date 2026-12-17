package engine

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// loadRT is the engine's state for the host's load (V0.engine-loadrt): the
// heavy gate (heavygate.go, heavyhold.go, heavyqueue.go), the memory guard
// (freezeguard.go, guardlog.go), the slots (slots.go), subagent admission
// (subagent_admission.go), reruns (rerun.go) and quiet waits (quietwait.go).
// It is a group of fields, not a component: it has no lock of its own
// beside heavyMu, and the fields marked "under mu" are guarded by e.mu,
// which they share with the thread maps by design (splitting it is how the
// #206 deadlock came about).
type loadRT struct {
	slotIdle   map[string]time.Time  // under mu: held slots without a live run, since
	quietWaits map[string]*quietWait // under mu: V0.195, thread → its CPU watch
	// V0.209: the heavy commands that carry each thread's admission.
	heavyMu    sync.Mutex
	heavyCalls map[string]map[string]bool // under heavyMu: thread → its running foreground calls
	heavyBg    map[string]bool            // under heavyMu: thread → a job outlives its call
	heavyClass map[string]string          // under heavyMu: thread → its newest heavy class at the gate (V0.rerun-classes)
	// heavyGranted: under heavyMu, thread → the class its hold (since) was
	// admitted for at the gate (V0.admission-tidy: a heavier one is admitted again).
	heavyGranted map[string]grantedClass
	// heavyLate: under heavyMu, thread → the Since of its hold taken for
	// work that already ran, flagged by the detector (V0.late-admission); a
	// later hold of the thread is not late.
	heavyLate map[string]time.Time
	// heldCalls: under heavyMu, thread → its tool calls held at the gate
	// until admitted (V0.heavy-hold-in-call).
	heldCalls map[string]map[*heldWait]bool
	// heldOwed: under heavyMu, the threads whose denied call kept its place
	// and is owed one wake (the cap, the owner's message).
	heldOwed map[string]bool
	// inGuard: the guard's tick runs; guardWakes (under heavyMu) are the
	// threads whose held calls it signals when it has stored its state
	// (V0.heavy-hold-flake).
	inGuard    atomic.Bool
	guardWakes map[string]bool
	// afterQueued: tests only, runs right after the gate's Acquire queued a
	// thread, before the gate looks at the queue (V0.heavy-gate-queued-race).
	afterQueued func(thread string)
	// heavyOpen: the threads with a heavy foreground call open, published for
	// admission, which reads it under the pool's lock (V0.admission-tidy).
	heavyOpen atomic.Pointer[map[string]bool]
	// heavyOpenN: how many heavy foreground calls each thread has open, published like heavyOpen (V0.freeze-controller).
	heavyOpenN atomic.Pointer[map[string]int]
	// guardMu serializes guardTick so concurrent callers (periodic Tick and
	// GuardNow) cannot race on e.load.gs or e.load.inGuard. Never taken under
	// e.mu.
	guardMu sync.Mutex
	// gs is the memory guard's state between ticks (V0.guard-tick: internal/guard
	// decides; the engine keeps it and applies the decisions), under mu.
	gs        guard.State
	jobThawed map[string]time.Time // under mu: owner → when the guard last thawed its job (V0.sim-fixes: its idle clock starts there)
	queuedAt  map[string]time.Time // under mu: when each waiting thread joined the queue (V0.load-tuning)
	// syncedWaiting: under mu, the pool's waiting list the last syncSlotQueue
	// applied to the records; the drift check holds the records to it
	// (V0.slot-queue-drift-race).
	syncedWaiting map[string]bool
	slotOverTold  map[string]time.Time           // under mu: owner → the hold already told
	guardLast     map[string]guardLine           // under mu: the guard's log lines, to say a repeat once a minute
	guardTrig     time.Time                      // under mu: the PSI trigger's last firing (V0.freeze-fast-class-name)
	guardEvents   []resource.GuardEvent          // under mu: the guard's last decisions, for the front
	guardPub      atomic.Pointer[resource.Guard] // atomic: the guard's view, published for readers without mu
	// V0.guard-wake (decision 0036 E1): the threads whose new heavy command
	// the gate held while memory was short, each since when it waits.
	// V0.gate-release-paced: the guard releases them one at a time;
	// gateReleased are the ones released whose command has not run again
	// yet (with the time they had waited from), gateRan when the last one
	// did. All under mu.
	gateHeld     map[string]gateTurn
	gateReleased map[string]gateTurn
	gateRan      time.Time
	gateSeq      uint64 // the last gateTurn.seq given
	// V0.heavy-queue: the owner's Run now, thread → the order of the presses
	// (the latest goes first), while it waits; heavyFrontSeq the last given.
	// Both under mu.
	heavyFront    map[string]uint64
	heavyFrontSeq uint64
	// V0.subagent-admission: heldBy is the subagent whose heavy command the
	// gate refused last on a thread (none: the thread's own agent); subWake
	// is the admission or recovery that waits for that subagent's next tool
	// call while it still runs. Both under mu.
	heldBy  map[string]subAgent
	subWake map[string]subWake
	// V0.rerun-classes: the threads whose killed job waits for its rerun
	// (thread → entry); the kills are gs.RerunKills.
	rerunWait map[string]string // under mu
}
