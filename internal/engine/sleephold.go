package engine

import (
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/sleephold"
	"github.com/meros/fyr/internal/stream"
)

// The sleep hold (V0.sleep-hold): before the host sleeps (logind's
// PrepareForSleep, inside its delay inhibitor) the engine freezes every
// thread's heavy work, and after the wake it keeps it frozen until the
// owner's session is unlocked and the host has been calm for a minute, or
// until the host has been awake for 10 min; then it thaws the work one job at
// a time (internal/sleephold has the rule). Meanwhile no new heavy job
// starts. The thread's row says "Waits while the computer wakes up", the
// host's banner offers Go on, and each agent is told at the thaw when its
// work stood still. A fyrd that stops ends the hold (ThawAtShutdown), a fyrd
// that starts thaws what the last one left (ThawLeftFrozen), and the launcher
// thaws the leaves SleepRecord kept when fyrd exits without either.

// SleepDeps are the host's job control for the sleep hold. Optional: without
// SleepJobs nothing freezes and the hold does nothing.
type SleepDeps struct {
	SleepJobs interface {
		FreezeForSleep() []cgroup.SleepLeaf
		SleepLeaves() []cgroup.SleepLeaf
		ThawForSleep(dir string) bool
		EndSleep() int
	}
	// SleepRecord keeps the leaves the hold keeps frozen where the launcher
	// reads them (nil or empty: none); optional.
	SleepRecord func(dirs []string)
}

// SleepState is the hold in GET /api/state (`wake`), the stream frame `wake`
// and host.wakeGoOn's reply; Phase "" when nothing is held.
type SleepState struct {
	Phase string     `json:"phase,omitempty"`
	Since *time.Time `json:"since,omitempty"`
	Woke  *time.Time `json:"woke,omitempty"`
	// Until is when the work goes on at the latest, unlocked or not.
	Until *time.Time `json:"until,omitempty"`
	// Jobs is how many pieces of work are held.
	Jobs int `json:"jobs,omitempty"`
	// Wait is what the hold waits for now: "sleep", "unlock", "calm" or
	// "release" (the work goes on one by one).
	Wait string `json:"wait,omitempty"`
}

// SleepHold is the host's sleep hold, a component of the Guard (heavy jobs and
// their freezes are its business), reached as e.Sleep. Its own lock, never
// held while the engine applies an input.
type SleepHold struct {
	// Deps is the job control; set by the wiring.
	Deps SleepDeps
	e    *Engine

	// The locks, in the order they are taken: markMu, jobsMu, mu.
	//
	// markMu orders the rows' updates (mark and tick), each from reading
	// the hold to its last write, so the last one written says the hold
	// now: a freeze's late mark cannot overwrite the wake's, and cannot
	// come after the thaw that ended it (V0.sleep-mark-order).
	markMu sync.Mutex
	// jobsMu keeps a freeze (Prepare) and a tick's thaw apart, so a tick
	// cannot end the hold over work that is just being frozen. No thread
	// record is written under it: Prepare runs inside logind's delay.
	jobsMu sync.Mutex
	// mu guards the fields below; no lock but the clock's is taken under it.
	mu     sync.Mutex
	h      sleephold.Hold
	locked *bool
	// asleepAt is time.Now at the freeze, with its monotonic clock, which
	// does not run while the host sleeps: a tick long after it means the
	// wake was missed.
	asleepAt time.Time
	threads  map[string]bool // the threads whose work the hold keeps
	jobs     int
	calm     bool
	sent     SleepState
	// why is the pool's Hold, read under the pool's lock; written under mu
	// with the phase it belongs to.
	why atomic.Pointer[string]
	// beforeMark runs before a mark's write, for the tests; nil otherwise.
	beforeMark func(thread string)
}

// missedWake is how long the hold waits, awake, for logind's wake signal.
const missedWake = 2 * time.Minute

func newSleepHold(e *Engine) *SleepHold { return &SleepHold{e: e} }

// HoldWhy is why no new heavy job may start now (the pool's Hold), "" when
// one may.
func (s *SleepHold) HoldWhy() string {
	if p := s.why.Load(); p != nil {
		return *p
	}
	return ""
}

func (s *SleepHold) setWhy(why string) {
	s.why.Store(&why)
}

// SleepPrepare is the host about to sleep (logind.Handler.Sleep): the heavy
// work freezes before it returns. The threads' records follow off logind's
// delay.
func (s *SleepHold) Prepare() {
	if s.Deps.SleepJobs == nil {
		return
	}
	s.jobsMu.Lock()
	s.mu.Lock()
	s.h.Sleep(s.e.Now())
	s.asleepAt = time.Now()
	s.setWhy("the computer sleeps")
	s.mu.Unlock()
	leaves := s.Deps.SleepJobs.FreezeForSleep()
	s.record(leaves)
	s.jobsMu.Unlock()
	log.Printf("sleep-hold: froze %d pieces of heavy work before the sleep", len(leaves))
	go s.mark()
}

// SleepResumed is the host awake again (logind.Handler.Resume).
func (s *SleepHold) Resumed() {
	s.mu.Lock()
	was := s.h.Phase
	s.h.Resume(s.e.Now())
	if was == sleephold.Asleep {
		s.setWhy("the computer wakes up; heavy jobs go on one by one once the owner is back")
	}
	s.mu.Unlock()
	if was != sleephold.Asleep {
		return
	}
	log.Printf("sleep-hold: the host woke; the held work waits for the unlock and a calm minute")
	s.mark()
}

// SleepLock is the owner's session lock (logind.Handler.Lock).
func (s *SleepHold) Lock(locked, known bool) {
	s.mu.Lock()
	if known {
		s.locked = &locked
	} else {
		s.locked = nil
	}
	s.mu.Unlock()
}

// SleepGoOn is the owner's Go on: everything held runs again now.
func (s *SleepHold) GoOn() SleepState {
	s.mu.Lock()
	s.h.GoOn(s.e.Now())
	s.mu.Unlock()
	log.Printf("sleep-hold: the owner let the held work go on")
	s.tick()
	return s.State()
}

// mark puts the hold's why, as the phase says now, on the rows of the
// threads it keeps now. It can run late (Prepare does not wait for it), so it
// reads both under markMu.
func (s *SleepHold) mark() {
	if s.Deps.SleepJobs == nil {
		return
	}
	s.markMu.Lock()
	defer s.markMu.Unlock()
	leaves := s.Deps.SleepJobs.SleepLeaves()
	threads := map[string]bool{}
	for _, l := range leaves {
		if l.Thread != "" {
			threads[l.Thread] = true
		}
	}
	s.mu.Lock()
	if s.h.Phase == sleephold.Off { // the hold ended meanwhile (Go on)
		s.mu.Unlock()
		return
	}
	if s.threads == nil {
		s.threads = map[string]bool{}
	}
	for th := range threads {
		s.threads[th] = true // a thread whose work ended meanwhile is freed by the tick
	}
	s.jobs = len(leaves)
	why := core.SleepWhyWaking
	if s.h.Phase == sleephold.Asleep {
		why = core.SleepWhyAsleep
	}
	s.mu.Unlock()
	for th := range threads {
		if s.beforeMark != nil {
			s.beforeMark(th)
		}
		if _, err := s.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindFrozen, Thread: th, Args: core.FrozenArgs{Key: core.SleepKey, Why: why}}); err != nil {
			log.Printf("sleep-hold %s: %v", th, err)
		}
	}
	s.publish()
}

// sleepTick moves the hold on (the engine's tick): it thaws what the rule
// says, tells each thread whose work runs again, and ends the hold.
func (s *SleepHold) tick() {
	if s.step() && s.e.Slots != nil {
		s.e.Slots.Fill()
	}
}

// step is the tick's work; true when the hold ended.
func (s *SleepHold) step() bool {
	s.markMu.Lock()
	defer s.markMu.Unlock()
	jobs := s.Deps.SleepJobs
	s.mu.Lock()
	if !s.h.Holding() || jobs == nil {
		s.mu.Unlock()
		return false
	}
	now := s.e.Now()
	if s.h.Phase == sleephold.Asleep && !s.asleepAt.IsZero() && time.Since(s.asleepAt) > missedWake {
		log.Printf("sleep-hold: no wake signal %s after the freeze while awake; counting the host as awake", missedWake)
		s.h.Resume(now)
	}
	locked := s.locked
	s.mu.Unlock()
	calm, memShort := false, false
	if s.e.Mech != nil {
		// the host's calm without its jobs: the held ones count as held.
		sig := s.e.Mech.Sample()
		calm, _ = guard.HostCalm(sig, resource.Snapshot{})
		memShort = sig.SwapFull || stalls(sig.Stall) || stalls(sig.AgentsStall)
	}
	s.jobsMu.Lock()
	leaves := jobs.SleepLeaves()
	s.mu.Lock()
	since := s.h.Since
	n := s.h.Step(now, sleephold.Seen{Locked: locked, Calm: calm, MemShort: memShort, Left: len(leaves)})
	ended := !s.h.Holding()
	s.calm = calm
	s.mu.Unlock()
	for i := 0; i < n && i < len(leaves); i++ {
		jobs.ThawForSleep(leaves[i].Dir)
	}
	if n > 0 {
		leaves = jobs.SleepLeaves()
	}
	if ended || len(leaves) == 0 {
		jobs.EndSleep()
		leaves = nil
	}
	s.record(leaves)
	// a thread none of whose work is held any more runs again.
	still := map[string]bool{}
	for _, l := range leaves {
		still[l.Thread] = true
	}
	s.mu.Lock()
	var freed []string
	for th := range s.threads {
		if !still[th] {
			freed = append(freed, th)
			delete(s.threads, th)
		}
	}
	s.jobs = len(leaves)
	if len(leaves) == 0 {
		s.h = sleephold.Hold{}
		ended = true
	}
	if ended {
		s.setWhy("")
	}
	s.mu.Unlock()
	s.jobsMu.Unlock()
	for _, th := range freed {
		s.stood(th, since, now)
	}
	if ended {
		log.Printf("sleep-hold: ended; new heavy jobs may start")
	}
	s.publish()
	return ended
}

func stalls(l resource.Stall) bool {
	return l == resource.StallElevated || l == resource.StallCritical
}

// stood ends the thread's sleep record and tells its agent when its work
// stood still.
func (s *SleepHold) stood(thread string, from, to time.Time) {
	if _, err := s.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSleepStood, Thread: thread, Args: core.SleepStoodArgs{From: from, To: to}}); err != nil {
		log.Printf("sleep-hold %s: %v", thread, err)
	}
}

// EndLeftSleepRecords ends, at a start, the sleep records the last fyrd left
// on threads: their work was thawed (ThawLeftFrozen, or the launcher).
func (s *SleepHold) EndLeftRecords() {
	now := s.e.Now()
	type left struct {
		id    string
		since time.Time
	}
	var ls []left
	s.e.mu.Lock()
	for id, t := range s.e.threads {
		if t.Frozen != nil && slices.Contains(t.Frozen.Keys, core.SleepKey) {
			ls = append(ls, left{id, t.Frozen.Since})
		}
	}
	s.e.mu.Unlock()
	for _, l := range ls {
		s.stood(l.id, l.since, now)
	}
}

func (s *SleepHold) record(leaves []cgroup.SleepLeaf) {
	if s.Deps.SleepRecord == nil {
		return
	}
	dirs := make([]string, 0, len(leaves))
	for _, l := range leaves {
		dirs = append(dirs, l.Dir)
	}
	s.Deps.SleepRecord(dirs)
}

// SleepState is the hold now.
func (s *SleepHold) State() SleepState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

func (s *SleepHold) stateLocked() SleepState {
	h := s.h
	if !h.Holding() {
		return SleepState{}
	}
	since := h.Since
	out := SleepState{Phase: string(h.Phase), Since: &since, Jobs: s.jobs}
	switch {
	case h.Phase == sleephold.Asleep:
		out.Wait = "sleep"
	case h.Phase == sleephold.Release:
		out.Wait = "release"
	case s.locked != nil && *s.locked:
		out.Wait = "unlock"
	default:
		out.Wait = "calm"
	}
	if !h.Woke.IsZero() {
		woke, until := h.Woke, h.Woke.Add(sleephold.MaxAwake)
		out.Woke = &woke
		if h.Phase == sleephold.Waking {
			out.Until = &until
		}
	}
	return out
}

// publishSleep sends the hold to the fronts when what they show changed.
func (s *SleepHold) publish() {
	s.mu.Lock()
	st := s.stateLocked()
	same := st.Phase == s.sent.Phase && st.Jobs == s.sent.Jobs && st.Wait == s.sent.Wait
	s.sent = st
	s.mu.Unlock()
	if same || s.e.Hub == nil {
		return
	}
	s.e.Hub.Send(stream.FrameWake, st)
}
