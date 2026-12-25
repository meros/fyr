// Admission is a host's slot admission policy (decision 0029 S2–S4): what a heavy job costs, whether the queue's head may start
// beside the jobs that hold slots, whether a later waiter may pass it (EASY
// backfill), and whether a holder is heavier than predicted. The rules
// themselves are DecideWith and EASY (admit.go) and resource.NeedOf; Admission
// feeds them the host's measures and the job tracker's learned classes.
//
// Locks: Cost, Admit and Backfill run under the pool's lock (slots.Pool
// calls them so); they call Host and Jobs, which take their own locks and
// never the pool's or the engine's. Nothing here takes a lock of its own.
package guard

import (
	"slices"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// Host is the host's measures: *hostload.Sampler.
type Host interface {
	Signals() resource.Signals
	// Undeclared lists the threads that run heavy work Fyr did not admit, from a published view.
	Undeclared() []resource.Undeclared
}

// Jobs is the job tracker: *jobs.Jobs.
type Jobs interface {
	Learned(class string) (resource.Learned, bool)
	ClassOf(thread, kind string) string
	// Qualify is class as thread's project names it.
	Qualify(thread, class string) string
	LiveUse(thread string) (cores float64, grew uint64, ok bool)
	Active(thread string) (time.Time, bool)
	// RaisePeak raises class's learned peak by the factor f.
	RaisePeak(class string, f float64) bool
}

// Pool is the queue the policy admits into: *Pool.
type Pool interface {
	Budget() resource.Factors
	Holding(owner string) (resource.Holder, bool)
}

// Admission is the policy of one pool. N is the host's `slots` setting (the
// prior is 1/N of the host); Now is time.Now when nil.
type Admission struct {
	Host   Host
	Jobs   Jobs
	Policy resource.Policy
	N      int
	Pool   Pool
	Now    func() time.Time
	// Open says a thread has a heavy call open (the engine's published view); nil is none. Under the pool's lock, so it must take
	// no lock the engine holds while it calls the pool.
	Open func(thread string) bool
	// OpenCalls is how many heavy foreground calls a thread has open; nil is none. Same lock rule as Open.
	OpenCalls func(thread string) int
	// Frozen says the memory guard holds a thread's job frozen; nil is none.
	// Same lock rule as Open.
	Frozen func(thread string) bool
}

// scaled is need for n of the same command at once.
func scaled(need resource.Need, n int) resource.Need {
	if n <= 1 {
		return need
	}
	return resource.Need{CPU: need.CPU * float64(n), Mem: need.Mem * uint64(n)}
}

// NewAdmission is the policy for pool, with n the host's `slots` setting as
// configured and the host's thresholds over the defaults (a value of 0 keeps
// the default).
func NewAdmission(pool Pool, n int, host Host, jobs Jobs, slowdownMax, memoryReserve float64) *Admission {
	p := resource.DefaultPolicy
	if slowdownMax > 0 {
		p.SlowdownMax = slowdownMax
	}
	if memoryReserve > 0 {
		p.MemoryReserve = memoryReserve
	}
	return &Admission{Host: host, Jobs: jobs, Policy: p, N: n, Pool: pool}
}

// Signals are the host's measures, as the pool reads them for its snapshot.
func (a *Admission) Signals() resource.Signals { return a.Host.Signals() }

func (a *Admission) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Predict is a job's need and its class's p90 wall time in seconds
// (decision 0029 S3): CPU and memory apart, the class's learned
// demand (cores) and peak (bytes); the prior (1/N of the host) and no wall
// time until the class is learned.
func (a *Admission) Predict(h resource.Holder) (need resource.Need, wall float64) {
	sig := a.Host.Signals()
	l, ok := a.Jobs.Learned(a.Jobs.ClassOf(h.Owner, h.Kind))
	if !ok {
		return resource.Prior(sig, a.N), 0
	}
	return resource.NeedOfLearned(l, sig, a.N), l.WallP90()
}

// unknownWall is the wall time a class not learned yet is ordered by.
const unknownWall = 3 * time.Minute

// Wall is how long h's job typically takes (its class's median), for the
// queue's order (V0.queue-fast-fair).
func (a *Admission) Wall(h resource.Holder) time.Duration {
	l, ok := a.Jobs.Learned(a.Jobs.ClassOf(h.Owner, h.Kind))
	if !ok || len(l.Walls) == 0 {
		return unknownWall
	}
	return time.Duration(l.WallTypical() * float64(time.Second))
}

// Instant says h's class is instant (resource.Learned.Instant): a priority hold never is.
func (a *Admission) Instant(h resource.Holder) bool {
	if h.Priority {
		return false
	}
	l, ok := a.Jobs.Learned(a.Jobs.ClassOf(h.Owner, h.Kind))
	return ok && l.Instant(a.Host.Signals())
}

// Short says h's class is short (resource.Learned.Short) and
// its memory cheap, so it may use the short lane (shortFits). A priority hold
// and a second run at once never are, nor is a class one of whose jobs in held
// has run past ShortLost: it is turning out long now, before it can teach it.
func (a *Admission) Short(h resource.Holder, held []resource.Holder) bool {
	if h.Priority || h.Instances > 1 {
		return false
	}
	class := a.Jobs.ClassOf(h.Owner, h.Kind)
	l, ok := a.Jobs.Learned(class)
	if !ok || !l.Short() || !Cheap(resource.Need{Mem: l.Peak}, a.Host.Signals()) {
		return false
	}
	return !slices.ContainsFunc(held, func(o resource.Holder) bool {
		return a.overlong(o) && !a.idle(o) && a.Jobs.ClassOf(o.Owner, o.Kind) == class
	})
}

func (a *Admission) overlong(h resource.Holder) bool {
	return a.now().Sub(h.Since) > time.Duration(resource.ShortLost*float64(time.Second))
}

// inLane says the holder o is a short job that still runs as one.
func (a *Admission) inLane(o resource.Holder) bool {
	return !a.overlong(o) && a.Short(o, nil)
}

// shortFits says whether a Short job may start beside held whatever the
// budgets and the slowdown say. It ends in seconds, so it
// neither waits for a share nor keeps one from the head for long. What still
// holds it: a critical stall, oomd's limit, memory that is not really free
// now (above the reserve, less what the lane's jobs may still grow), and the
// lane: its jobs together may ask for ShortLane of the CPU, or one job runs;
// while the host thrashes, one job. The long jobs' growth to come is not
// taken off: a short job has given its memory back before they reach it.
func (a *Admission) shortFits(c resource.Holder, held []resource.Holder) bool {
	sig := a.Host.Signals()
	need, _ := a.Predict(c)
	if sig.CPU <= 0 || sig.Memory == 0 {
		return false // the fixed count holds
	}
	if ok, _, _ := a.instant(need); !ok {
		return false
	}
	lane, grow, n := need.CPU, uint64(0), 0
	for _, o := range held {
		if a.inLane(o) {
			u, g := a.cost(o)
			lane, grow, n = lane+u.CPU, grow+g, n+1
		}
	}
	if n > 0 {
		if thrash, _ := Thrashing(sig, a.Policy); thrash || lane > ShortLane*sig.CPU+1e-9 {
			return false
		}
	}
	if sig.Headroom == nil {
		return true
	}
	return float64(need.Mem+grow) <= (*sig.Headroom-sig.Reserve(a.Policy))*float64(sig.Memory)
}

// Live is what a holder uses now: its cores and how much its memory grew
// since the grant; false without a reading.
func (a *Admission) Live(h resource.Holder) (resource.Need, bool) {
	cores, grew, ok := a.Jobs.LiveUse(h.Owner)
	return resource.Need{CPU: cores, Mem: grew}, ok
}

// Cost is a holder's need for the budget: the prior for a priority hold (the
// deploy's tests); for an idle hold (no heavy command for IdleAfter) a
// little CPU and the memory it holds; else the prediction, at least what it
// uses now.
func (a *Admission) Cost(h resource.Holder) resource.Need {
	need, _ := a.cost(h)
	return need
}

// cost is Cost and what the holder may still grow: its need's memory less
// what it grew since the grant; all of it without a
// reading yet, nothing for an idle hold (its need is what it holds).
func (a *Admission) cost(h resource.Holder) (need resource.Need, grow uint64) {
	sig := a.Host.Signals()
	l, isLive := a.Live(h)
	switch {
	case h.Priority:
		need = resource.Prior(sig, a.N)
	case a.idle(h):
		return resource.Need{CPU: IdleShare * sig.CPU, Mem: l.Mem}, 0
	default:
		need, _ = a.Predict(h)
		// a thread that runs several heavy commands at
		// once holds the need of each; the hold was one need however many ran
		// (on 26 Nov a thread's lint run started every 30 s and the pool
		// counted one).
		if a.OpenCalls != nil {
			need = scaled(need, a.OpenCalls(h.Owner))
		}
		if isLive {
			need = need.Max(l)
		}
	}
	if a.Frozen != nil && a.Frozen(h.Owner) {
		need.CPU = 0 // it uses none until its thaw; its memory stays reserved
	}
	if need.Mem > l.Mem {
		grow = need.Mem - l.Mem
	}
	return need, grow
}

// ClassNeed is the need of thread's heavy command of class (the gate's
// match, before its project), as Predict counts it.
func (a *Admission) ClassNeed(thread, class string) resource.Need {
	sig := a.Host.Signals()
	l, ok := a.Jobs.Learned(a.Jobs.Qualify(thread, class))
	if !ok {
		return resource.Prior(sig, a.N)
	}
	return resource.NeedOfLearned(l, sig, a.N)
}

// ClassTinyMemory says thread's heavy command of class proves tiny memory
// (resource.Learned.TinyMemory).
func (a *Admission) ClassTinyMemory(thread, class string) bool {
	l, ok := a.Jobs.Learned(a.Jobs.Qualify(thread, class))
	return ok && l.TinyMemory(a.Host.Signals())
}

// idle: no heavy command or busy reading for IdleAfter, and no heavy
// call open. a quiet call (a test waiting on a server) kept
// its hold for up to HeavyCallStale but counted as idle after 3 min.
func (a *Admission) idle(h resource.Holder) bool {
	if a.Open != nil && a.Open(h.Owner) {
		return false
	}
	at, ok := a.Jobs.Active(h.Owner)
	return ok && a.now().Sub(at) >= IdleAfter
}

// heldNeeds is the holders' needs, and sig with their growth still to come
// (decision 0029 section 3 rule 3 takes it off the headroom). One pass over
// the holders, under the pool's lock like Cost.
func (a *Admission) heldNeeds(held []resource.Holder) ([]resource.Need, resource.Signals) {
	sig := a.Host.Signals()
	out := make([]resource.Need, len(held))
	for i, h := range held {
		var g uint64
		out[i], g = a.cost(h)
		sig.Growth += g
	}
	return out, sig
}

// extras is the use of the threads that run heavy work Fyr did not admit; it counts beside the admitted jobs, except the head's own (its
// request stands in for it, which DecideWith handles), and a holder's own
// (a thread just admitted keeps its flag until the
// detector's next reading, and its held need already stands for that use).
func (a *Admission) extras(held []resource.Holder) []resource.Extra {
	var out []resource.Extra
	for _, u := range a.Host.Undeclared() {
		if slices.ContainsFunc(held, func(h resource.Holder) bool { return h.Owner == u.Thread }) {
			continue
		}
		out = append(out, resource.Extra{Owner: u.Thread, Name: u.Name, Need: resource.Need{CPU: u.CPU, Mem: u.Mem}})
	}
	// a running service's memory is reserved from its
	// learned peak while it runs.
	if sv, ok := a.Host.(interface{ ServiceExtras() []resource.Extra }); ok {
		out = append(out, sv.ServiceExtras()...)
	}
	return out
}

// Admit decides whether head may start beside held (decision 0029 S2): a
// budget of costs, gated by the slowdown and memory; one job always runs.
// It returns why not and the binding resource.
func (a *Admission) Admit(head resource.Holder, held []resource.Holder) (bool, string, string) {
	need, _ := a.Predict(head)
	if head.Instances <= 1 && a.Instant(head) {
		return a.instant(need)
	}
	if a.Short(head, held) && a.shortFits(head, held) {
		return true, "", ""
	}
	needs, sig := a.heldNeeds(held)
	// a stream of short jobs beside the budget must not keep
	// the queue's head out of it, so a head that has waited ShortYield does not
	// count their CPU. Their memory always counts.
	if a.now().Sub(head.Since) >= ShortYield {
		for i, h := range held {
			if a.inLane(h) {
				needs[i].CPU = 0
			}
		}
	}
	// a grow for another run at once is decided for one
	// more run beside the ones that go now. They are held need, so the pool's
	// "one job always runs" does not wave through the thread that is the only
	// holder: its first run runs, the others fit or wait (on 26 Nov the thread
	// asking for a fifth lint run was admitted as if alone). The runs that go
	// are counted when it is decided, not when the grow queued: they may have
	// ended since.
	if head.Instances > 1 && a.OpenCalls != nil {
		if n := a.OpenCalls(head.Owner); n > 0 {
			running := scaled(need, n)
			needs = append(needs, running)
			// What they may still grow counts against the headroom as it does
			// for any holder: all of it without a
			// reading, else less what the thread grew since its grant.
			grew := uint64(0)
			if l, ok := a.Live(head); ok {
				grew = l.Mem
			}
			if running.Mem > grew {
				sig.Growth += running.Mem - grew
			}
		}
	}
	return DecideWith(a.Policy, sig, a.Pool.Budget(), a.N, needs, a.extras(held), head.Owner, need)
}

// instant decides an Instant class's job as if nothing
// held a slot: it costs about nothing, so no budget holds it back, but memory
// short with a full swap, a critical stall and oomd's limit still do.
func (a *Admission) instant(need resource.Need) (bool, string, string) {
	return DecideWith(a.Policy, a.Host.Signals(), a.Pool.Budget(), a.N, nil, nil, "", need)
}

// Backfill is EASY backfill: c may pass the head when it fits now and is
// cheap, or ends (its class's p90) before the earliest running job is
// expected to.
func (a *Admission) Backfill(head, c resource.Holder, held []resource.Holder) bool {
	need, wall := a.Predict(c)
	if c.Instances <= 1 && a.Instant(c) {
		ok, _, _ := a.instant(need)
		return ok
	}
	if a.Short(c, held) && a.shortFits(c, held) {
		return true
	}
	needs, sig := a.heldNeeds(held)
	if ok, _, _ := DecideWith(a.Policy, sig, a.Pool.Budget(), a.N, needs, a.extras(held), c.Owner, need); !ok {
		return false
	}
	ends := make([]time.Time, len(held))
	for i, h := range held {
		if _, w := a.Predict(h); w > 0 {
			ends[i] = h.Since.Add(time.Duration(w * float64(time.Second)))
		}
	}
	return EASY(a.now(), Cheap(need, sig), wall, ends)
}

// Over says whether owner's job is heavier than predicted, in either
// resource, by more than an eighth of the host, with its class and
// its live and predicted use in percent of the host.
func (a *Admission) Over(owner string) (class string, live, predicted float64, over bool) {
	h, ok := a.Pool.Holding(owner)
	if !ok {
		return "", 0, 0, false
	}
	sig := a.Host.Signals()
	p, _ := a.Predict(h)
	l, ok := a.Live(h)
	pc, pm := p.Shares(sig)
	lc, lm := l.Shares(sig)
	over = ok && (lc > pc+CheapShare || lm > pm+CheapShare)
	return a.Jobs.ClassOf(owner, h.Kind), resource.Pct(max(lc, lm)), resource.Pct(max(pc, pm)), over
}

// RerunWall is how long a run of thread's held job's class takes (its p90
// wall), false when the class has none learned: a kill
// costs at most that.
func (a *Admission) RerunWall(thread string) (time.Duration, bool) {
	hd, ok := a.Pool.Holding(thread)
	if !ok {
		return 0, false
	}
	l, ok := a.Jobs.Learned(a.Jobs.ClassOf(thread, hd.Kind))
	if !ok || len(l.Walls) == 0 {
		return 0, false
	}
	return time.Duration(l.WallP90() * float64(time.Second)), true
}

// RerunPeakRaise is the factor a killed job's class's learned peak is raised
// by: it was killed for its memory.
const RerunPeakRaise = 1.2

// RerunRaise raises the learned peak of thread's held job's class, before
// its admission goes back.
func (a *Admission) RerunRaise(thread string) {
	if hd, ok := a.Pool.Holding(thread); ok {
		a.Jobs.RaisePeak(a.Jobs.ClassOf(thread, hd.Kind), RerunPeakRaise)
	}
}

// Thrashing: the host thrashes, so agents wait.
func (a *Admission) Thrashing() (bool, string) {
	return Thrashing(a.Host.Signals(), a.Policy)
}
