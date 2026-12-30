// Package guard is the resource guard's owner: the policy that admits,
// freezes, thaws and kills heavy work, over a Mechanism that does it on one
// host. It holds admission (Admission, DecideWith, EASY), the budget
// controller (AIMD), and the memory guard's tick (Tick), which makes every
// decision of a tick from its inputs and an explicit State. internal/slots
// keeps the queue, and the engine
// gathers the inputs and applies the decisions.
//
// The policy never names a mechanism's package: internal/hostload implements
// Mechanism with cgroup v2 where the host has the tree, and with the process
// table (SIGSTOP and SIGCONT on each thread's process tree) on macOS and on
// Linux without cgroups. Both speak internal/guard/resource.
package guard

import "github.com/meros/fyr/internal/guard/resource"

// Mechanism is the guard's one way to a host: read its signals, find the heavy
// work on it, and freeze, thaw or kill a thread's work. A thread's work is its
// admitted job, or (undeclared) the heavy work it runs without one.
//
// A host that cannot do a thing answers so (false, 0 or none): without
// cgroups nothing says how long work was frozen, and no read-back is counted.
// Where nothing can be measured or stopped there is no Mechanism at all (nil),
// and the guard does nothing.
//
// The engine calls every method without its lock.
type Mechanism interface {
	// Sample reads the host's signals now.
	Sample() resource.Signals
	// Freeze stops a thread's admitted job, false when nothing was stopped;
	// Thaw resumes it (decision 0029 S5).
	Freeze(thread string) bool
	Thaw(thread string)
	// FreezeUndeclared stops the heavy work a thread runs without an
	// admission, false when there was none to stop; ThawUndeclared resumes it
	// (decision 0032).
	FreezeUndeclared(thread string) bool
	ThawUndeclared(thread string)
	// Kill kills a thread's job, or its undeclared work, and says how many
	// processes it killed (decision 0036 (F)).
	Kill(thread string, undeclared bool) int

	Work
	Parts
}

// Work is what one host tells of the threads' work.
type Work interface {
	// Flags are the threads that run undeclared heavy work now (the
	// detector's published view).
	Flags() []resource.Undeclared
	// FlagNow flags at once the thread whose work grew most over the memory
	// threshold, without the detector's window, and returns it ("" for none).
	FlagNow() string
	// Mem is a thread's memory now, kept at a freeze for the wake rule
	// (decision 0036 E3).
	Mem(thread string) uint64
	// Empty says thread's frozen job (undeclared: work) holds no process any
	// more: its work ended, the freeze holds nothing and is released.
	Empty(thread string, undeclared bool) bool
	// FrozenUsec is how long thread's job (undeclared: work) has been frozen
	// in all, false where the kernel does not say (decision 0036 E6).
	FrozenUsec(thread string, undeclared bool) (uint64, bool)
}

// Parts is what the guard reads of a thread's undeclared work on one host,
// and how its parts take turns (decision 0032 slice 2): the
// tick's View answers from it, and Rotate applies a Rotate decision.
type Parts interface {
	// RootsMem is what the processes of thread's flagged work hold, false
	// when thread is not flagged.
	RootsMem(thread string) (uint64, bool)
	// Units are the parts of thread's flagged work, each with its command.
	Units(thread string) []resource.WorkUnit
	// Rotate lets the part with pid active run and freezes the others; false
	// when it did not take.
	Rotate(thread string, units []resource.WorkUnit, active int) bool
	// Faults is thread's read-back counter (major faults, in bytes).
	Faults(thread string) uint64
}
