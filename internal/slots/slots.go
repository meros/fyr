// Package slots runs at most N heavy jobs (test suites, builds, e2e runs)
// at once across a host's threads. The others wait in a
// queue: first come, first served within a project priority (a new waiter
// goes ahead of the lower ones), a priority waiter (the
// self-deploy's tests) ahead of the rest. Nobody takes a slot from its holder. N 0 is
// off: every acquire holds at once and nothing is kept. The holders and
// the queue live in the store's KV table, so they survive a restart.
package slots

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/kvstore"

	"github.com/meros/fyr/internal/lockwatch"
)

// Default is N when the host sets none, or a negative one.
const Default = 2

// The backfill cap (EASY): a head is passed at most BackfillPasses times,
// and not at all once it has waited BackfillFor; a high head never by a low
// job.
const (
	BackfillPasses = 3
	BackfillFor    = 10 * time.Minute
)

// key is where the pool is kept in the store's KV table.
const key = "slots"

// Pool is one host's slots.
type Pool struct {
	// OnGrant hears a queued Acquire's owner get its slot later, outside
	// the lock; a Wait's grant is its return instead.
	OnGrant func(owner, kind string)
	Now     func() time.Time
	// Admit decides whether head may start beside held (decision 0029 S2),
	// and why not; nil is the count rule. It runs under the pool's lock and
	// must not call the pool.
	// It also names the resource that binds (resource.ResCPU or resource.ResMem;
	// resource.ResHeadroom).
	Admit func(head resource.Holder, held []resource.Holder) (bool, string, string)
	// Cost is a holder's need (learned, or live while it runs) for the
	// snapshot; optional. Host is the host's measures and capacity (the percentages); optional. Both run under the pool's lock.
	Cost func(h resource.Holder) resource.Need
	Host func() resource.Signals
	// Undeclared lists the threads that run heavy work without an admission, for the snapshot; optional, under the pool's lock, so it reads
	// a published view and waits for nothing.
	Undeclared func() []resource.Undeclared
	// Guard is the memory guard's published view (decision 0032), for the
	// snapshot; optional, under the pool's lock, so it reads a published copy.
	Guard func() *resource.Guard
	// Backfill decides whether c, behind a head that does not fit, may
	// start now without delaying it (decision 0029 S3, EASY); nil never.
	// Under the pool's lock, like Admit.
	Backfill func(head, c resource.Holder, held []resource.Holder) bool
	// Instant says c's class is instant and costs about nothing: it backfills past the cap (BackfillPasses,
	// BackfillFor) and does not count as a pass. Optional; under the pool's
	// lock, like Admit.
	Instant func(c resource.Holder) bool
	// Short says c's class ends within seconds: it too
	// backfills past the cap and is no pass, but a low one never passes a high
	// head. Optional; under the pool's lock, like Admit.
	Short func(c resource.Holder, held []resource.Holder) bool
	// Rank is an owner's project priority: 1 high, 0
	// normal, -1 low; nil ranks all alike. It places a new waiter, under the
	// pool's lock, so it must read a published value and not call the pool.
	Rank func(owner string) int
	// Hold says why h may not start now, "" when it may: the sleep hold
	// (V0.sleep-hold) keeps the queue while the host wakes, and a quiet turn
	// (V0.quiet-turns) other threads' jobs. A held head holds nobody behind
	// it that may start. Optional; under the pool's lock, so it must read a
	// published value.
	Hold func(h resource.Holder) string
	// Wall is how long a waiter's job typically takes; with it the pool
	// orders the queue itself (order.go), nil keeps the order of arrival.
	// Optional; under the pool's lock, like Admit.
	Wall func(h resource.Holder) time.Duration
	// Group names what an owner shares the host as (its project), "" for
	// none; same rule as Rank.
	Group func(owner string) string

	mu   lockwatch.Mutex
	pub  atomic.Pointer[resource.Snapshot] // the last snapshot, for View
	n    int
	kv   kvstore.Table
	held []resource.Holder
	wait []waiter
	why  string
	// binding is the resource that holds the head back.
	binding string
	// Decision 0029 S4, per resource: the budget factors (zero bits
	// is Full), why, and the last grant. The bits are atomic, since Admit
	// reads Budget under p.mu.
	budgetWhy string
	lastGrant time.Time
	cpuBits   atomic.Uint64
	memBits   atomic.Uint64
	// passes: the head (owner and since) and how often backfill passed it.
	passHead  string
	passSince time.Time
	passes    int
}

// New is a pool of n slots kept in memory only: 0 is off, below 0 Default.
func New(n int) *Pool {
	if n < 0 {
		n = Default
	}
	return &Pool{n: n}
}

// SetUnwatched disables lockwatch holder tracking on the pool's mutex, for
// tight single-goroutine test simulations.
func (p *Pool) SetUnwatched() { p.mu.Unwatched = true }

// Open is New with the holders and the queue loaded from kv and written
// back on every change. A priority wait is never kept: it ends with its
// daemon.
func Open(n int, kv kvstore.Table) *Pool {
	p := New(n)
	if p.n == 0 || kv == nil {
		return p
	}
	p.kv = kv
	if raw, _ := kv.GetKV(key); raw != "" {
		var s resource.Snapshot
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			log.Printf("slots: stored pool unreadable, starting empty: %v", err)
		} else {
			p.held, p.wait = s.Held, waiters(s.Waiting)
		}
	}
	return p
}

// Admitter is the policy a pool admits by: *guard.Admission.
type Admitter interface {
	Signals() resource.Signals
	Cost(h resource.Holder) resource.Need
	Admit(head resource.Holder, held []resource.Holder) (bool, string, string)
	Backfill(head, c resource.Holder, held []resource.Holder) bool
}

// Install makes a the pool's policy: its measures, costs, admission and
// backfill.
func (p *Pool) Install(a Admitter) {
	p.Host = a.Signals
	p.Cost = a.Cost
	p.Admit = a.Admit
	p.Backfill = a.Backfill
	if i, ok := a.(interface{ Instant(resource.Holder) bool }); ok {
		p.Instant = i.Instant
	}
	if s, ok := a.(interface {
		Short(resource.Holder, []resource.Holder) bool
	}); ok {
		p.Short = s.Short
	}
	if w, ok := a.(interface {
		Wall(resource.Holder) time.Duration
	}); ok {
		p.Wall = w.Wall
	}
}

// Off reports a pool of 0 slots: no limit.
func (p *Pool) Off() bool { return p.n == 0 }

func (p *Pool) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// save writes the holders and the queue without priority waits; call it
// with p.mu held.
func (p *Pool) save() {
	if p.kv == nil {
		return
	}
	keep := func(hs []resource.Holder) []resource.Holder {
		out := []resource.Holder{}
		for _, h := range hs {
			if !h.Priority {
				out = append(out, h)
			}
		}
		return out
	}
	b, _ := json.Marshal(resource.Snapshot{N: p.n, Held: keep(p.held), Waiting: keep(holders(p.wait))})
	if err := p.kv.SetKV(key, string(b)); err != nil {
		log.Printf("slots: store: %v", err)
	}
}

func index(hs []resource.Holder, owner string) int {
	return slices.IndexFunc(hs, func(h resource.Holder) bool { return h.Owner == owner })
}

// waiter is one entry of the queue: the holder and, for a Wait, the channel
// its grant closes (nil for an Acquire). The channel stays in the pool: a
// snapshot or the store holds the Holder alone.
type waiter struct {
	resource.Holder
	ready chan struct{}
}

func waitIndex(ws []waiter, owner string) int {
	return slices.IndexFunc(ws, func(w waiter) bool { return w.Owner == owner })
}

// waiters is a stored queue as the pool keeps it: no Wait outlives its daemon.
func waiters(hs []resource.Holder) []waiter {
	if hs == nil {
		return nil
	}
	out := make([]waiter, len(hs))
	for i, h := range hs {
		out[i] = waiter{Holder: h}
	}
	return out
}

// holders is the queue without its channels.
func holders(ws []waiter) []resource.Holder {
	out := make([]resource.Holder, len(ws))
	for i, w := range ws {
		out[i] = w.Holder
	}
	return out
}

// Acquire takes a slot for owner at once, or queues it. held: owner holds
// a slot now; else ahead is how many wait before it. Asking again answers
// the same and does not queue twice. Off: always held, nothing kept.
func (p *Pool) Acquire(owner, kind string) (held bool, ahead int) {
	if p.Off() {
		return true, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if index(p.held, owner) >= 0 {
		return true, 0
	}
	if i := waitIndex(p.wait, owner); i >= 0 {
		return false, i
	}
	h := resource.Holder{Owner: owner, Kind: kind, Since: p.now()}
	defer p.save()
	if len(p.wait) == 0 && p.admitLocked(h) {
		p.held = append(p.held, h)
		p.lastGrant = h.Since
		return true, 0
	}
	asked := len(p.wait) == 0 // h is the head and was just refused
	p.wait = slices.Insert(p.wait, p.placeLocked(owner), waiter{Holder: h})
	// Decision 0029 S3: it may start at once behind a head that does not fit.
	// the head is asked first unless it was just refused, so
	// a new job never backfills past a head that fits now (and uses one of its
	// passes).
	var granted []resource.Holder
	if asked {
		granted = p.backfillLocked(nil)
	} else {
		granted = p.promoteLocked()
	}
	mine := false
	var others []resource.Holder
	for _, g := range granted {
		if g.Owner == owner {
			mine = true
		} else {
			others = append(others, g)
		}
	}
	if len(others) > 0 && p.OnGrant != nil {
		on := p.OnGrant
		defer func() {
			for _, g := range others {
				on(g.Owner, g.Kind)
			}
		}()
	}
	if mine {
		return true, 0
	}
	return false, waitIndex(p.wait, owner)
}

// RankAfter is how long a waiter waits before a later one of a higher
// project priority may no longer go ahead of it: a
// normal project's job is late behind a high one, and a low one's behind a
// normal one, never starved. high against low has no such
// limit (see before).
const RankAfter = 20 * time.Minute

// before says a job of project rank a always goes ahead of one of rank b,
// however long b has waited: high before low. On a busy
// day a dozen low waiters had all waited over an hour, so a new high waiter
// went to the back of the queue and waited as long as they did. A low job
// still runs whenever no high one waits, and normal keeps RankAfter against
// both: a thread outside any project is neither the owner's work nor what
// they put last.
func before(a, b int) bool { return a > 0 && b < 0 }

// placeLocked is where a new waiter of owner goes in the queue: behind the priority waits, every waiter of its own
// project priority or higher, and every waiter that has waited RankAfter;
// ahead of the rest. Without Rank, or with every waiter ranked alike, that
// is the end. The waiters already queued keep their order, so the owner's
// order stands. a high waiter goes ahead of every
// low one however long it waited, so it is never placed behind the first
// low waiter, even where an old normal waiter stands behind that one. Call
// it with p.mu held.
func (p *Pool) placeLocked(owner string) int {
	if p.Rank == nil {
		return len(p.wait)
	}
	mine, now := p.Rank(owner), p.now()
	at, first := 0, -1
	for i, w := range p.wait {
		r := p.Rank(w.Owner)
		if !w.Priority && before(mine, r) {
			if first < 0 {
				first = i
			}
			continue
		}
		if w.Priority || r >= mine || now.Sub(w.Since) >= RankAfter {
			at = i + 1
		}
	}
	if first >= 0 && at > first {
		at = first
	}
	return at
}

// TryAcquire takes a slot for owner only if one is free for it now, and never
// queues it: a learned command must not wait. Whoever waits goes first.
func (p *Pool) TryAcquire(owner, kind string) bool {
	if p.Off() {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if index(p.held, owner) >= 0 {
		return true
	}
	h := resource.Holder{Owner: owner, Kind: kind, Since: p.now()}
	if len(p.wait) > 0 || !p.admitLocked(h) {
		return false
	}
	defer p.save()
	p.held = append(p.held, h)
	p.lastGrant = h.Since
	return true
}

// Grow admits owner, which holds a slot, again for a heavier job of kind: a thread that holds one for `go test./...` and starts
// `yarn e2e` was let through unchecked. Its need is decided beside the other
// holders (its own hold left out), which admits the difference. When it does
// not fit, owner waits in the queue as a new job does and keeps its hold
// meanwhile; the grant replaces the hold. held: it fits now; else ahead is how
// many wait before it.
func (p *Pool) Grow(owner, kind string) (held bool, ahead int) {
	return p.GrowFor(owner, kind, 0)
}

// GrowFor is Grow for instances heavy commands at once (0 and 1 are one): the waiter's need is counted that many times.
func (p *Pool) GrowFor(owner, kind string, instances int) (held bool, ahead int) {
	if p.Off() {
		return true, 0
	}
	p.mu.Lock()
	if index(p.held, owner) < 0 {
		p.mu.Unlock()
		return false, -1
	}
	if i := waitIndex(p.wait, owner); i >= 0 {
		p.mu.Unlock()
		return false, i
	}
	h := resource.Holder{Owner: owner, Kind: kind, Since: p.now(), Instances: instances}
	if len(p.wait) == 0 && p.admitLocked(h) {
		p.mu.Unlock()
		return true, 0
	}
	asked := len(p.wait) == 0
	p.wait = slices.Insert(p.wait, p.placeLocked(owner), waiter{Holder: h})
	// A queue whose holders all wait to grow may now admit its head (the
	// progress rule in admitLocked).
	var told []resource.Holder
	if !asked {
		for _, g := range p.promoteLocked() {
			if g.Owner == owner {
				held = true
			} else {
				told = append(told, g)
			}
		}
	}
	p.save()
	ahead = waitIndex(p.wait, owner)
	on := p.OnGrant
	p.mu.Unlock()
	if on != nil {
		for _, g := range told {
			on(g.Owner, g.Kind)
		}
	}
	if held {
		return true, 0
	}
	return false, ahead
}

// Take gives owner's held slot back without handing it on and calls nobody,
// so it is safe under a caller's lock; the caller then calls Fill.
func (p *Pool) Take(owner string) bool {
	if p.Off() {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	i := index(p.held, owner)
	if i < 0 {
		return false
	}
	defer p.save()
	p.held = slices.Delete(p.held, i, i+1)
	return true
}

// Wait takes a slot for owner with priority, blocking until it holds one
// or ctx ends; release gives it back. Off: at once.
func (p *Pool) Wait(ctx context.Context, owner, kind string) (release func(), err error) {
	if p.Off() {
		return func() {}, nil
	}
	release = func() { p.Release(owner) }
	p.mu.Lock()
	if !slices.ContainsFunc(p.wait, func(w waiter) bool { return w.Priority }) && p.admitLocked(resource.Holder{Owner: owner, Kind: kind, Priority: true}) {
		p.held = append(p.held, resource.Holder{Owner: owner, Kind: kind, Since: p.now(), Priority: true})
		p.mu.Unlock()
		return release, nil
	}
	h := waiter{Holder: resource.Holder{Owner: owner, Kind: kind, Since: p.now(), Priority: true}, ready: make(chan struct{})}
	at := slices.IndexFunc(p.wait, func(w waiter) bool { return !w.Priority })
	if at < 0 {
		at = len(p.wait)
	}
	p.wait = slices.Insert(p.wait, at, h)
	p.mu.Unlock()
	select {
	case <-h.ready:
		return release, nil
	case <-ctx.Done():
		p.mu.Lock()
		if i := waitIndex(p.wait, owner); i >= 0 && p.wait[i].ready == h.ready {
			p.wait = slices.Delete(p.wait, i, i+1)
			p.mu.Unlock()
			return nil, ctx.Err()
		}
		p.mu.Unlock()
		// Granted as ctx ended: give it back.
		p.Release(owner)
		return nil, ctx.Err()
	}
}

// Release gives owner's slot back, or takes it out of the queue; false
// when it had neither. The next waiters get the free slots.
func (p *Pool) Release(owner string) bool {
	if p.Off() {
		return false
	}
	p.mu.Lock()
	found := false
	if i := index(p.held, owner); i >= 0 {
		p.held = slices.Delete(p.held, i, i+1)
		found = true
	}
	// a holder may also wait to Grow.
	if i := waitIndex(p.wait, owner); i >= 0 {
		p.wait = slices.Delete(p.wait, i, i+1)
		found = true
	}
	p.fillLocked()
	return found
}

// Fill hands the free slots to the next waiters; after a load with a
// larger N, the owner calls it once OnGrant is set.
func (p *Pool) Fill() {
	if p.Off() {
		return
	}
	p.mu.Lock()
	p.fillLocked()
}

// fillLocked promotes waiters, saves, unlocks p.mu and tells the agents.
func (p *Pool) fillLocked() {
	told := p.promoteLocked()
	p.save()
	on := p.OnGrant
	p.mu.Unlock()
	if on != nil {
		for _, h := range told {
			on(h.Owner, h.Kind)
		}
	}
}

// promoteLocked grants the queue's head while it fits, then (decision 0029
// S3) backfills later jobs that Backfill allows, at most BackfillPasses
// times per head and not once the head waited BackfillFor. It returns the
// grants to tell (a priority Wait's grant closes its channel instead). Call
// it with p.mu held.
func (p *Pool) promoteLocked() []resource.Holder {
	var told []resource.Holder
	p.sortLocked()
	for len(p.wait) > 0 && p.admitLocked(p.wait[0].Holder) {
		told = p.grantLocked(0, told)
		p.sortLocked() // the grant counts against its project's next waiter
	}
	return p.backfillLocked(told)
}

// grantLocked moves wait[i] to held and returns told with it, unless it is a
// priority Wait (its channel is closed instead). Call it with p.mu held.
func (p *Pool) grantLocked(i int, told []resource.Holder) []resource.Holder {
	w := p.wait[i]
	h := w.Holder
	p.wait = slices.Delete(p.wait, i, i+1)
	h.Since, h.Pin, h.PinAt = p.now(), 0, 0
	p.lastGrant = h.Since
	if w.ready != nil {
		close(w.ready)
	} else {
		told = append(told, h)
	}
	if j := index(p.held, h.Owner); j >= 0 {
		p.held[j] = h // a Grow's grant replaces the hold
		return told
	}
	p.held = append(p.held, h)
	return told
}

// backfillLocked is promoteLocked's second half: later jobs Backfill lets
// pass a head that does not fit (EASY, capped). Call it with p.mu held.
func (p *Pool) backfillLocked(told []resource.Holder) []resource.Holder {
	grant := func(i int) { told = p.grantLocked(i, told) }
	if len(p.wait) < 2 {
		return told
	}
	if p.holdLocked(p.wait[0].Holder) != "" {
		// The head is held, not short of room: each job behind it that is not
		// held is decided as a head. Why the queue waits stays the head's.
		why, binding := p.why, p.binding
		for i := 1; i < len(p.wait); {
			if c := p.wait[i].Holder; p.holdLocked(c) == "" && p.admitLocked(c) {
				grant(i)
				continue
			}
			i++
		}
		p.why, p.binding = why, binding
		return told
	}
	if p.Backfill == nil {
		return told
	}
	head := p.wait[0].Holder
	if p.passHead != head.Owner || !p.passSince.Equal(head.Since) {
		p.passHead, p.passSince, p.passes = head.Owner, head.Since, 0
	}
	for i := 1; i < len(p.wait); {
		c := p.wait[i].Holder
		others := p.othersLocked(c.Owner)
		instant := p.Instant != nil && p.Instant(c)
		short := p.Short != nil && p.Short(c, others)
		capped := !short && (p.passes >= BackfillPasses || p.now().Sub(head.Since) >= BackfillFor)
		// a low job never passes a high head: its
		// estimate can be wrong, and the high one's wait is what counts.
		if p.Rank != nil && before(p.Rank(head.Owner), p.Rank(c.Owner)) {
			capped = true
		}
		if (!capped || instant) && p.holdLocked(c) == "" && p.Backfill(head, c, others) {
			grant(i)
			if !instant && !short {
				p.passes++
			}
			continue
		}
		i++
	}
	return told
}

// holdLocked is why h is held now, "" when it is not. Call it with p.mu held.
func (p *Pool) holdLocked(h resource.Holder) string {
	if p.Hold == nil {
		return ""
	}
	return p.Hold(h)
}

// admitLocked asks Admit (else the count rule) about head and keeps why it
// waits; call it with p.mu held.
func (p *Pool) admitLocked(head resource.Holder) bool {
	if why := p.holdLocked(head); why != "" {
		p.why, p.binding = why, ""
		return false
	}
	others := p.othersLocked(head.Owner)
	// when the head holds a slot and waits to grow, and every
	// other holder waits to grow too, no holder runs ungrown: each one's decision
	// would count the others' holds, and none would ever be admitted. The head is
	// then decided as with nothing held (one job always runs), the memory rules
	// still applying.
	if index(p.held, head.Owner) >= 0 && !slices.ContainsFunc(others, func(h resource.Holder) bool { return waitIndex(p.wait, h.Owner) < 0 }) {
		others = nil
	}
	if p.Admit == nil {
		ok := len(others) < p.n
		p.why = ""
		return ok
	}
	ok, why, binding := p.Admit(head, others)
	p.why, p.binding = why, binding
	if ok {
		p.why, p.binding = "", ""
	}
	return ok
}

// othersLocked is a copy of the holders without owner's own hold: a holder
// that waits to Grow is decided beside the others. Call it
// with p.mu held.
func (p *Pool) othersLocked(owner string) []resource.Holder {
	return slices.DeleteFunc(slices.Clone(p.held), func(h resource.Holder) bool { return h.Owner == owner })
}

// Budget is the budget per resource as a share of the host: Full, or what
// S4's controller set. It takes no lock: Admit calls it under p.mu.
func (p *Pool) Budget() resource.Factors {
	f := resource.Full
	if b := p.cpuBits.Load(); b != 0 {
		f.CPU = math.Float64frombits(b)
	}
	if b := p.memBits.Load(); b != 0 {
		f.Mem = math.Float64frombits(b)
	}
	return f
}

// N is the host's `slots` setting: the fixed count without measures, and
// what the prior and the AIMD floor are made of.
func (p *Pool) N() int { return p.n }

// SetBudget sets the budget and why (decision 0029 S4), and grants the
// queue what now fits.
func (p *Pool) SetBudget(f resource.Factors, why string) {
	if p.Off() {
		return
	}
	p.mu.Lock()
	p.budgetWhy = why
	p.cpuBits.Store(math.Float64bits(f.CPU))
	p.memBits.Store(math.Float64bits(f.Mem))
	p.fillLocked()
}

// Binding is the resource that holds the queue's head back, "" when none,
// as the snapshot sends it.
func (p *Pool) Binding() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return resource.Wire(p.binding)
}

// LastGrant is when the pool last admitted a job.
func (p *Pool) LastGrant() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastGrant
}

// Holding reports owner's slot.
func (p *Pool) Holding(owner string) (resource.Holder, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := index(p.held, owner); i >= 0 {
		return p.held[i], true
	}
	return resource.Holder{}, false
}

// Snapshot copies the pool.
func (p *Pool) Snapshot() resource.Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshotLocked()
}

// View is the pool for a reader that must not wait (GET
// /api/load): a fresh copy when the lock is free, else the last copy any
// Snapshot or View took.
func (p *Pool) View() resource.Snapshot {
	if p.mu.TryLock() {
		defer p.mu.Unlock()
		return p.snapshotLocked()
	}
	if v := p.pub.Load(); v != nil {
		return *v
	}
	return p.Snapshot()
}

func (p *Pool) snapshotLocked() resource.Snapshot {
	s := resource.Snapshot{N: p.n, Held: make([]resource.Holder, len(p.held)), Waiting: holders(p.wait)}
	copy(s.Held, p.held)
	if p.Guard != nil {
		s.Guard = p.Guard()
	}
	if len(s.Waiting) > 0 {
		s.Why = p.why
	}
	if len(s.Waiting) > 0 {
		s.Binding, s.Bound = resource.Wire(p.binding), p.binding
	}
	n := float64(p.n)
	f := p.Budget()
	if f != resource.Full {
		b := max(f.CPU, f.Mem) * n // the old one-number budget, for older fronts
		s.Budget, s.BudgetWhy = &b, p.budgetWhy
	}
	pct := func(v float64) *float64 { return &v }
	var host resource.Signals
	if p.Host != nil {
		host = p.Host()
	}
	measured := p.Cost != nil && host.CPU > 0 && host.Memory > 0
	if !measured {
		// Without measures: the fixed count, each job 1/N.
		for i := range s.Held {
			s.Held[i].Pct = resource.Pct(1 / n)
		}
		for i := range s.Waiting {
			s.Waiting[i].Pct = resource.Pct(1 / n)
		}
		s.UsedPct = pct(resource.Pct(float64(len(s.Held)) / n))
		if len(s.Waiting) > 0 {
			s.NeedPct = pct(s.Waiting[0].Pct)
		}
		pub := s
		pub.Held, pub.Waiting = slices.Clone(s.Held), slices.Clone(s.Waiting)
		p.pub.Store(&pub)
		return s
	}
	fill := func(h *resource.Holder) resource.Need {
		need := p.Cost(*h)
		c, m := need.Shares(host)
		h.Need, h.CPUPct, h.MemPct = &need, resource.Pct(c), resource.Pct(m)
		h.Pct = max(h.CPUPct, h.MemPct)
		h.Cost = float64(int(max(c, m)*n*100+0.5)) / 100
		return need
	}
	var used resource.Need
	old := 0.0
	for i := range s.Held {
		used = used.Plus(fill(&s.Held[i]))
		old += s.Held[i].Cost
	}
	if p.Undeclared != nil {
		var ux resource.Need
		for _, u := range p.Undeclared() {
			c, m := resource.Need{CPU: u.CPU, Mem: u.Mem}.Shares(host)
			u.CPUPct, u.MemPct = resource.Pct(c), resource.Pct(m)
			s.Undeclared = append(s.Undeclared, u)
			ux = ux.Plus(resource.Need{CPU: u.CPU, Mem: u.Mem})
		}
		if len(s.Undeclared) > 0 {
			c, m := ux.Shares(host)
			s.UndeclaredCPUPct, s.UndeclaredMemPct = pct(resource.Pct(c)), pct(resource.Pct(m))
			used = used.Plus(ux)
		}
	}
	for i := range s.Waiting {
		fill(&s.Waiting[i])
	}
	s.Used = pct(float64(int(old*100+0.5)) / 100)
	uc, um := used.Shares(host)
	s.CPUPct, s.MemPct = pct(resource.Pct(uc)), pct(resource.Pct(um))
	s.CPUBudgetPct, s.MemBudgetPct = pct(resource.Pct(f.CPU)), pct(resource.Pct(f.Mem))
	s.CPUFreePct, s.MemFreePct = pct(max(0, resource.Pct(f.CPU-uc))), pct(max(0, resource.Pct(f.Mem-um)))
	rc, rm := uc/max(f.CPU, 1e-9), um/max(f.Mem, 1e-9)
	if rm > rc {
		s.UsedPct, s.Tight = pct(resource.Pct(rm)), resource.ResMem
	} else {
		s.UsedPct, s.Tight = pct(resource.Pct(rc)), resource.ResCPU
	}
	if len(s.Waiting) > 0 {
		s.NeedPct = pct(s.Waiting[0].Pct)
	}
	pub := s
	pub.Held, pub.Waiting = slices.Clone(s.Held), slices.Clone(s.Waiting)
	p.pub.Store(&pub)
	return s
}

// Reorder is the owner's order of the queue: the listed
// owners that wait without priority go first, in the given order, and the
// other waiters follow in their own order; priority waiters stay ahead of
// all of them and cannot be moved. An owner that no longer waits is
// ignored, so a page that read the queue a moment ago cannot drop anyone.
// It returns the pool as it is now.
func (p *Pool) Reorder(owners []string) resource.Snapshot {
	if p.Off() {
		return p.Snapshot()
	}
	p.mu.Lock()
	var pri, rest []waiter
	for _, h := range p.wait {
		if h.Priority {
			pri = append(pri, h)
		} else {
			rest = append(rest, h)
		}
	}
	next, pins, at := pri, 0, p.now().UnixNano()
	for _, o := range owners {
		if i := waitIndex(rest, o); i >= 0 {
			w := rest[i]
			pins++
			w.Pin, w.PinAt = pins, at
			next = append(next, w)
			rest = slices.Delete(rest, i, i+1)
		}
	}
	for i := range rest { // pinned before: they stay the owner's, behind these
		if rest[i].Pin > 0 {
			pins++
			rest[i].Pin = pins
		}
	}
	p.wait = append(next, rest...)
	p.sortLocked()
	p.save()
	p.mu.Unlock()
	return p.Snapshot()
}

// Unqueue takes owner's place in the queue away and leaves a slot it holds
// alone (the owner cancelled the job that waits); false when
// it did not wait. Fyr's own tests (priority waiters) are not cancelled here.
func (p *Pool) Unqueue(owner string) bool {
	if p.Off() {
		return false
	}
	p.mu.Lock()
	i := waitIndex(p.wait, owner)
	if i < 0 || p.wait[i].Priority {
		p.mu.Unlock()
		return false
	}
	p.wait = slices.Delete(p.wait, i, i+1)
	p.fillLocked() // unlocks
	return true
}
