package guard

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// The memory guard's tick (V0.guard-tick): Tick makes every decision the
// guard takes on a tick, from its inputs and its state, and returns them with
// the next state. It freezes the work that grows most while memory is short,
// thaws and wakes what may run again, kills rerunnable work, takes turns
// among the parts of undeclared work, and tells the threads; the engine only
// applies the decisions (through Mechanism and its own records) and turns the
// notices into Inputs.
//
// Some decisions need the host's answer before the tick can go on: whether a
// freeze took, how many processes a kill found, which thread the fast flag
// picked, a reading taken after a freeze. Such a decision is an ask (Ask set).
// Tick stops at the first ask without an answer in Inputs.Answers and returns
// the decisions up to it; the caller applies them, adds the ask's answer and
// calls Tick again with the same state. Tick is deterministic, so the second
// call returns the same decisions first and goes on from the answer. Run does
// that loop.
//
// The tick's parts (V0.guard-tick-split): this file holds its types and the
// ask/answer replay; tick_freeze.go when and what to freeze, tick_thaw.go
// the thaws and the wake rule, tick_undeclared.go undeclared work,
// tick_turns.go work that takes turns, tick_rerun.go the kill and rerun,
// tick_gate.go the gate's release, tick_memory.go the memory notice, and
// endoomd.go the end before oomd. decide.go holds the pure rules they apply.

// Kind is what a Decision does.
type Kind int

const (
	// Log writes Msg to the log; with a Key, once a minute while it repeats.
	Log Kind = iota
	// Record adds Event, with the Signals it was taken on, to the guard's
	// history (decision 0032).
	Record
	// Notify tells Thread's agent of a pause, resume, kill or retry: Args are
	// the slot-pause notice's (decision 0029).
	Notify
	// NotifyMemory tells Thread that memory is short and its job grew most
	// (Why, Grew); nothing is stopped (decision 0029 S2).
	NotifyMemory
	// Freeze freezes Thread's admitted job. Ask: OK, and Mem, the thread's
	// memory read just before the freeze (V0.guard-refreeze: the freeze
	// reclaims its pages, so a read after it is what is left in RAM).
	Freeze
	// FreezeUndeclared freezes Thread's undeclared work. Ask: OK.
	FreezeUndeclared
	// Thaw thaws Thread's job; with Undeclared, its undeclared work.
	Thaw
	// Rotate lets PID of Thread's Units run and freezes the others (decision
	// 0032 slice 2). With Ask set the answer's OK says whether it took.
	Rotate
	// Kill kills Thread's job, or (Undeclared) its undeclared work. Ask: N,
	// the processes killed.
	Kill
	// FlagNow flags at once the thread whose work grew most
	// (V0.freeze-fast-class-name). Ask: Thread ("" for none) and Flags, the
	// flags read after.
	FlagNow
	// ReadSignals reads the host's signals now. Ask: Signals.
	ReadSignals
	// ReadGrowth reads how much each of Threads' jobs grew. Ask: Growth.
	ReadGrowth
	// ReadTurn reads Thread's work units and read-back counter now. Ask:
	// Units, Faults.
	ReadTurn
	// Raise raises the learned peak of Thread's admitted job's class
	// (V0.rerun-classes), before Release.
	Raise
	// Release gives Thread's admission back: its killed job is admitted again
	// when it reruns.
	Release
	// Thawed says Thread's job thawed At: its idle clock starts there
	// (V0.sim-fixes (1)).
	Thawed
	// RerunWait says Thread's job was killed for Entry and its rerun waits at
	// the gate (V0.rerun-classes).
	RerunWait
	// KeepKills keeps Kills, the rerunnable classes' kills of the last hour,
	// across a restart (V0.survive-update).
	KeepKills
	// ReleaseGate lets the next command the gate held run (V0.guard-wake E1,
	// V0.gate-release-paced): the oldest held thread's. Ask: Threads, the
	// thread released (none when nothing is held), to be told to retry, and
	// Killed, the command Fyr killed for it when that put it there.
	ReleaseGate
	// HoldKilled puts Thread on the gate's hold for Entry, the job Fyr just
	// killed (V0.killed-job-wake): its release wakes the thread once to run it
	// again, and meanwhile the thread shows as waiting on the host.
	HoldKilled
)

// Decision is one thing the guard decides on a tick. Kind says which fields
// it reads.
type Decision struct {
	Kind       Kind
	Thread     string
	Undeclared bool
	// Ask: the tick waits for the answer (see Tick).
	Ask bool
	// Log: Key ("" logs every time) and Msg.
	Key, Msg string
	// Record.
	Event   resource.GuardEvent
	Signals resource.Signals
	// Notify.
	Args map[string]any
	// NotifyMemory.
	Why  string
	Grew uint64
	// Rotate.
	Units []resource.WorkUnit
	PID   int
	// RerunWait, Thawed.
	Entry string
	At    time.Time
	// ReadGrowth.
	Threads []string
	// KeepKills.
	Kills map[string][]time.Time
}

// Answer is the host's answer to an ask; Decision's kinds say which fields.
type Answer struct {
	OK      bool
	N       int
	Mem     uint64
	Thread  string
	Flags   []resource.Undeclared
	Signals resource.Signals
	Growth  map[string]uint64
	Units   []resource.WorkUnit
	Faults  uint64
	Threads []string
	Killed  string
}

// View is what the tick reads of the host besides Inputs. The engine answers
// each question from one reading per tick, so the answers stay the same for
// the whole tick (and every call of Tick in it); a missing dependency answers
// the zero value.
type View interface {
	// Growth is how much a holder's memory grew since its grant.
	Growth(thread string) uint64
	// Mem is a thread's memory now.
	Mem(thread string) uint64
	// Service says thread's heavy work is a service, never frozen (decision
	// 0036 (D)).
	Service(thread string) bool
	// Empty says thread's frozen job (undeclared: work) cgroup holds no
	// process any more.
	Empty(thread string, undeclared bool) bool
	// RootsMem is the memory of the roots of thread's episode of undeclared
	// work; false when unread.
	RootsMem(thread string) (uint64, bool)
	// Units are the parts of thread's undeclared work, nil when the host
	// cannot take turns.
	Units(thread string) []resource.WorkUnit
	// Faults is what thread has read back so far, in bytes.
	Faults(thread string) uint64
	// FrozenUsec is the cgroup's frozen_usec, false where the kernel has none.
	FrozenUsec(thread string, undeclared bool) (uint64, bool)
	// Wall is the learned wall time (p90) of thread's admitted job's class.
	Wall(thread string) (time.Duration, bool)
	// Class is thread's newest heavy class at the gate.
	Class(thread string) string
	// Rerunnable is the owner's entry a class or command matches, "" for none
	// or when this host cannot kill.
	Rerunnable(class, command string) string
	// Exists says the engine knows thread.
	Exists(thread string) bool
	// Rank is thread's project priority (V0.project-priority): 1 high, 0
	// normal, -1 low (V0.guard-priority).
	Rank(thread string) int
}

// Can says which of the host's controls are wired; the guard skips what it
// cannot do.
type Can struct {
	Guard      bool // freeze, thaw and the signals: the tick's freezes at all
	Undeclared bool // freeze and thaw undeclared work
	FlagNow    bool
	Rerun      bool // the owner's rerunnable classes are read
	Kill       bool // and a job can be killed
	End        bool // a thread's work can be killed before oomd (V0.oomd-frozen-work)
	Memory     bool // the signals and the jobs' growth: the memory notice
}

// Inputs are what one tick reads.
type Inputs struct {
	Now time.Time
	// Signals are the host's signals at the start of the tick; Trig is the
	// PSI trigger's last firing (V0.freeze-fast-class-name).
	Signals resource.Signals
	Trig    time.Time
	Policy  resource.Policy
	// Held are the pool's holders; Flags the threads that run undeclared
	// heavy work; Running the threads whose agent runs.
	Held    []resource.Holder
	Flags   []resource.Undeclared
	Running []string
	// V0.gate-release-paced: GateHeld is how many threads' heavy commands
	// the gate holds and has not released yet; GateRan when the last thread
	// it released ran its command (zero: none has since).
	GateHeld int
	GateRan  time.Time
	// V0.gate-release-room: GateNext is the memory the next held command is
	// predicted to take (its class's learned peak, else the prior); 0 unknown.
	GateNext uint64
	Can      Can
	View     View
	// Answers are the answers to the tick's asks so far, in order.
	Answers []Answer
}

// State is what the guard keeps from one tick to the next.
type State struct {
	// Frozen is what the guard holds frozen now, the newest last.
	Frozen []Frozen
	// FrozeHolds are the holds the guard froze (owner → the hold and how
	// often). V0.guard-refreeze: a hold may be frozen again; the thaw cap
	// (V0.freeze-cycle-cap) bounds how often.
	FrozeHolds map[string]FrozeHold
	// UndFroze is, per thread, what the guard froze of its episode.
	UndFroze map[string]UndFreeze
	// Short: memory was short at the last tick, since ShortSince.
	Short      bool
	ShortSince time.Time
	// V0.guard-wake (decision 0036 E3): Cap is the agents' memory when the
	// stall first went critical in this episode; OKSince since when memory is
	// fine (zero: it is not); LastWake the last wake.
	Cap      uint64
	OKSince  time.Time
	LastWake time.Time
	// RerunKills are each rerunnable class's kills (the last hour).
	RerunKills map[string][]time.Time
	// MemTold: the memory notice told a thread in this episode.
	MemTold bool
	// V0.freeze-cycle-cap: each thread's thaws in the last ThawWindow, jobs
	// and undeclared work alike.
	Thaws map[string][]time.Time
	// V0.oomd-frozen-work: since when the agents' stall is at or over oomd's
	// limit (zero: it is not).
	OverOomd time.Time
	// V0.gate-release-paced: when the gate last let a held thread's command
	// run (zero: nothing is being released).
	GateReleased time.Time
}

// FrozeHold is one hold the guard froze: its grant and how often it froze it.
type FrozeHold struct {
	Since time.Time
	N     int
}

// clone is s with its own maps and slices, so a tick never writes the
// caller's.
func (s State) clone() State {
	s.Frozen = slices.Clone(s.Frozen)
	s.FrozeHolds = maps.Clone(s.FrozeHolds)
	if s.FrozeHolds == nil {
		s.FrozeHolds = map[string]FrozeHold{}
	}
	s.UndFroze = maps.Clone(s.UndFroze)
	if s.UndFroze == nil {
		s.UndFroze = map[string]UndFreeze{}
	}
	s.RerunKills = maps.Clone(s.RerunKills)
	s.Thaws = maps.Clone(s.Thaws)
	if s.Thaws == nil {
		s.Thaws = map[string][]time.Time{}
	}
	return s
}

// stop ends a tick at an ask without an answer.
type stop struct{}

// tick is one call of Tick.
type tick struct {
	in    Inputs
	st    State
	out   []Decision
	asked int
	flags []resource.Undeclared
}

// Tick decides one tick of the guard from in and st, and returns the
// decisions in the order they apply and the next state. When it asked more
// than in.Answers answer (Waits), the tick waits for the last decision's
// answer: next is st unchanged, and the caller calls Tick again with the
// answer added to in.Answers.
func Tick(in Inputs, st State) (ds []Decision, next State) {
	t := &tick{in: in, st: st.clone(), flags: in.Flags}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stop); !ok {
				panic(r)
			}
			ds, next = t.out, st
		}
	}()
	t.freezeGuard()
	t.memoryGuard()
	return t.out, t.st
}

// Run runs one tick to its end: it applies each decision with apply, in
// order and once, answers the asks with what apply returns, and returns the
// next state.
func Run(in Inputs, st State, apply func(Decision) Answer) State {
	done := 0
	for {
		ds, next := Tick(in, st)
		waits := Waits(in, ds)
		for _, d := range ds[done:] {
			a := apply(d)
			if d.Ask {
				in.Answers = append(in.Answers, a)
			}
		}
		done = len(ds)
		if !waits {
			return next
		}
	}
}

// Waits says the tick that returned ds waits for an answer: it asked more
// than in.Answers answer.
func Waits(in Inputs, ds []Decision) bool {
	n := 0
	for _, d := range ds {
		if d.Ask {
			n++
		}
	}
	return n > len(in.Answers)
}

func (t *tick) emit(d Decision) { t.out = append(t.out, d) }

// ask emits d as an ask and returns its answer, or stops the tick.
func (t *tick) ask(d Decision) Answer {
	d.Ask = true
	t.emit(d)
	if t.asked >= len(t.in.Answers) {
		panic(stop{})
	}
	a := t.in.Answers[t.asked]
	t.asked++
	return a
}

func (t *tick) log(format string, a ...any) {
	t.emit(Decision{Kind: Log, Msg: fmt.Sprintf(format, a...)})
}

// once logs a decision that repeats every tick once a minute (guardOnce).
func (t *tick) once(key, msg string) { t.emit(Decision{Kind: Log, Key: key, Msg: msg}) }

func (t *tick) record(ev resource.GuardEvent, sig resource.Signals) {
	t.emit(Decision{Kind: Record, Event: ev, Signals: sig})
}

func (t *tick) notify(thread string, args map[string]any) {
	t.emit(Decision{Kind: Notify, Thread: thread, Args: args})
}
