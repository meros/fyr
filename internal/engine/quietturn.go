package engine

import (
	"fmt"
	"log"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/calmline"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// Quiet turns (V0.quiet-turns), the part of the calm line that keeps the
// computer calm for one thread: while a turn clears or runs, the pool holds
// new heavy jobs of other threads (HoldWhy), and on each tick the engine
// looks whether anything else made load. internal/calmline has the rule and
// its limits; the turn is stored on the thread (core.QuietTurn).

const (
	// OwnerFresh is how long after the owner wrote to a thread its heavy jobs
	// go past a quiet turn: the owner goes before the line.
	OwnerFresh = 30 * time.Minute
	// quietCores is how many cores a thread's work that was not admitted uses
	// before it counts as a disturbance: memory it only holds disturbs nobody.
	quietCores = 1.0
	// quietNoises is how many disturbances a report names.
	quietNoises = 5
)

// quietHold is what the pool reads, under its own lock: who has the quiet,
// why the others wait, and whose jobs pass.
type quietHold struct {
	thread, why string
	pass        map[string]bool
}

// noise is one disturbance of the quiet that runs now.
type noise struct {
	from, to time.Time
	what     string
}

// quietTurn is the engine's part of the turn that clears or runs now.
type quietTurn struct {
	turns calmline.Turns
	hold  atomic.Pointer[quietHold]
	since time.Time // since when the host is calm but for the jobs that wait
	noise []noise
	seen  time.Time     // the last look
	cpu   time.Duration // the thread's CPU time then
	cpuOK bool
	used  map[string]time.Duration // look.used then
	loud  int                      // looks in a row with others' load
	blind bool                     // the rest of the computer's load could not be read
	ran   bool                     // the thread was seen to work in its turn
	plug  bool                     // plugged in at the last look
	spoke map[string]time.Time     // when the owner last wrote, by thread
	front map[string]bool          // the jobs the owner moved first in this turn
}

// HoldWhy is why h may not start now (the pool's Hold), "" when it may. The
// thread that has the quiet, the owner's own (written to lately, Run now) and
// Fyr's deploys pass; a merge train waits as the others do.
func (c *CalmLine) HoldWhy(h resource.Holder) string {
	p := c.quiet.hold.Load()
	if p == nil || h.Owner == p.thread || p.pass[h.Owner] || h.Priority && !strings.HasPrefix(h.Owner, "train:") {
		return ""
	}
	return p.why
}

// ownerSpoke notes that the owner wrote to thread: its heavy jobs pass.
func (c *CalmLine) ownerSpoke(thread string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.quiet.spoke == nil {
		c.quiet.spoke = map[string]time.Time{}
	}
	c.quiet.spoke[thread] = c.e.Now()
	c.letPassLocked()
}

// ownerFirst notes the owner's Run now on thread's waiting job: it passes.
func (c *CalmLine) ownerFirst(thread string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.quiet.front == nil {
		c.quiet.front = map[string]bool{}
	}
	c.quiet.front[thread] = true
	c.letPassLocked()
}

// passLocked is whose jobs go past a quiet now.
func (c *CalmLine) passLocked() map[string]bool {
	out, now := map[string]bool{}, c.e.Now()
	for th, at := range c.quiet.spoke {
		if now.Sub(at) >= OwnerFresh {
			delete(c.quiet.spoke, th)
			continue
		}
		out[th] = true
	}
	for th := range c.quiet.front {
		out[th] = true
	}
	return out
}

func (c *CalmLine) letPassLocked() {
	if p := c.quiet.hold.Load(); p != nil {
		c.quiet.hold.Store(&quietHold{thread: p.thread, why: p.why, pass: c.passLocked()})
	}
}

// look is what one tick reads for the quiet turns, before c.mu.
type look struct {
	now    time.Time
	sig    resource.Signals
	sigOK  bool
	snap   resource.Snapshot
	calm   bool   // but for the jobs that wait, and thread's own
	busy   string // why it is not
	works  bool   // thread has a live run or a background job
	plug   bool   // plugged in
	gone   bool   // thread left (settled, archived, on hold, deleted)
	open   string // the thread whose record has an open turn, "" for none
	turn   *core.QuietTurn
	cpu    time.Duration
	cpuOK  bool
	used   map[string]time.Duration // the CPU time of the threads flagged with work that was not admitted
	titles map[string]string
	left   func(resource.Holder) (time.Duration, bool)
}

func works(t *core.Thread) bool { return t.Running || t.Starting != nil || t.RunsAdmittedWork() }

// began says t has a command in the background that it started since at: its
// quiet turn goes on for it, also when it uses no CPU.
func began(t *core.Thread, at time.Time) bool {
	return slices.ContainsFunc(t.Tasks, func(k core.Task) bool {
		return k.Status == core.TaskRunning && k.StartedAt != nil && !k.StartedAt.Before(at)
	})
}

func (l look) title(thread string) string {
	if s := l.titles[thread]; s != "" {
		return "\"" + s + "\""
	}
	return "another thread"
}

// others are the heavy jobs that run now and are not thread's.
func (l look) others(thread string) []resource.Holder {
	return slices.DeleteFunc(slices.Clone(l.snap.Held), func(h resource.Holder) bool { return h.Owner == thread })
}

func (l look) jobs(thread string, pass map[string]bool) calmline.Jobs {
	j := calmline.Jobs{Known: true}
	for _, h := range l.others(thread) {
		j.Others++
		left, ok := l.left(h)
		j.Known = j.Known && ok
		j.Left = max(j.Left, left)
	}
	for _, w := range l.snap.Waiting {
		j.First = j.First || w.Priority || pass[w.Owner]
	}
	return j
}

// worked says that u used the CPU since the last look. The flag alone does not:
// it stays while a thread holds the memory of a job that ended, also one from
// before the turn. Where the CPU time cannot be read, the flag counts.
func (q *quietTurn) worked(l look, u resource.Undeclared) bool {
	now, ok := l.used[u.Thread]
	if !ok {
		return !u.Paused
	}
	was, ok := q.used[u.Thread]
	return ok && l.now.After(q.seen) && (now-was).Seconds()/l.now.Sub(q.seen).Seconds() >= quietCores
}

// watchLocked looks for load that is not the turn's own.
func (c *CalmLine) watchLocked(l look) {
	q := &c.quiet
	me := q.turns.Thread
	add := func(what string) {
		if n := len(q.noise); n > 0 && q.noise[n-1].what == what {
			q.noise[n-1].to = l.now
			return
		}
		from := l.now
		if !q.seen.IsZero() && q.seen.After(q.turns.From) {
			from = q.seen
		}
		q.noise = append(q.noise, noise{from, l.now, what})
	}
	if !q.seen.IsZero() && l.now.Sub(q.seen) > calmline.Lost {
		add("Fyr could not look (the computer slept or Fyr was busy)")
	}
	heard := false
	for _, h := range l.others(me) {
		heard = true
		if h.Priority {
			add("Fyr's own tests or a deploy ran")
		} else {
			add("a heavy job of " + l.title(h.Owner) + " ran")
		}
	}
	for _, u := range l.snap.Undeclared {
		if u.Thread != me && q.worked(l, u) {
			heard = true
			add(l.title(u.Thread) + " ran heavy work")
		}
	}
	if s := l.sig; s.Stall == resource.StallElevated || s.Stall == resource.StallCritical || s.SwapFull {
		add("memory ran short")
	}
	if l.plug != q.plug { // a computer on battery may run slower
		if q.plug = l.plug; l.plug {
			add("the charger was connected")
		} else {
			add("the charger was pulled, and the computer ran on battery from then")
		}
	}
	// The rest of the computer: its busy cores less the thread's own. Two
	// looks in a row, since the two are not read over the same seconds.
	switch {
	case !l.sigOK || l.sig.HostBusy == nil || !l.cpuOK:
		q.blind = true
	case q.cpuOK && l.now.After(q.seen):
		own := (l.cpu - q.cpu).Seconds() / l.now.Sub(q.seen).Seconds() / float64(c.cores())
		if rest := *l.sig.HostBusy - max(0, own); rest >= guard.CalmBusy {
			q.loud++
			if q.loud >= 2 && !heard { // a job already named is the load
				add("other programs on the computer were busy")
			}
		} else {
			q.loud = 0
		}
	}
	q.seen, q.cpu, q.cpuOK, q.used = l.now, l.cpu, l.cpuOK, l.used
	q.ran = q.ran || l.works
}

func (c *CalmLine) cores() int {
	if c.Cores > 0 {
		return c.Cores
	}
	return runtime.NumCPU()
}

// reportLocked says whether the computer stayed calm in the turn.
func (c *CalmLine) reportLocked(now time.Time) string {
	q := &c.quiet
	at := func(t time.Time) string { return t.Local().Format("15:04:05") }
	from, to := at(q.turns.From), at(now)
	var s string
	if len(q.noise) == 0 {
		s = fmt.Sprintf("The computer stayed calm from %s to %s.", from, to)
	} else {
		var ns []string
		for i, n := range q.noise {
			if i == quietNoises {
				ns = append(ns, fmt.Sprintf("and %d more", len(q.noise)-i))
				break
			}
			ns = append(ns, fmt.Sprintf("%s-%s %s", at(n.from), at(n.to), n.what))
		}
		s = fmt.Sprintf("The computer did NOT stay calm from %s to %s: %s. What you measured then may be wrong: do not report it as a result; measure again or say so.", from, to, strings.Join(ns, "; "))
	}
	if q.blind {
		s += " Fyr could watch only the agents' heavy jobs here, not the other programs."
	}
	return s
}

// againLine tells the agent what core.QuietTurn.repeats gives it.
var againLine = fmt.Sprintf(" Ask for the quiet again within %d min and you keep the place in the line you had.", int(core.QuietAgainIn/time.Minute))

// finish ends the turn that runs, tells its thread's record, and lets the
// queue go on. It returns the report.
func (c *CalmLine) finish(why string, tell bool) string { return c.finishAs(why, "", tell) }

// finishAs is finish with a line of its own before the report.
func (c *CalmLine) finishAs(why, lead string, tell bool) string {
	now := c.e.Now()
	c.mu.Lock()
	if c.quiet.turns.Phase != calmline.On {
		c.mu.Unlock()
		return ""
	}
	thread, report, noisy := c.quiet.turns.Thread, lead+c.reportLocked(now), len(c.quiet.noise) > 0 && lead == "" // the owner ended it: no new turn is offered
	log.Printf("calm line: quiet ended thread=%s after %s: %s; %d disturbances", thread, now.Sub(c.quiet.turns.From).Round(time.Second), why, len(c.quiet.noise))
	c.quiet.turns.End(now)
	c.releaseLocked()
	c.mu.Unlock()
	if t, ok := c.e.Thread(thread); ok && noisy && t.Quiet != nil && t.Quiet.Again < core.QuietAgainMax {
		report += againLine
	}
	if _, err := c.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindQuietEnd, Thread: thread, Args: core.QuietEndArgs{Report: report, Tell: tell, Disturbed: noisy}}); err != nil {
		log.Printf("calm line: quiet end %s: %v", thread, err)
	}
	c.fill()
	return report
}

// releaseLocked lets the held jobs go; fill hands them their places.
func (c *CalmLine) releaseLocked() {
	c.quiet.hold.Store(nil)
	c.quiet.front = nil
}

func (c *CalmLine) fill() {
	if c.e.Slots != nil {
		c.e.Slots.Fill()
	}
}

// GiveBack is the agent's end of the quiet turn its watch rule got: the
// report, and false when rule is no quiet turn of thread's.
func (c *CalmLine) GiveBack(thread, rule string) (string, bool) {
	t, ok := c.e.Thread(thread)
	if !ok || t.Quiet == nil || t.Quiet.Rule != rule {
		return "", false
	}
	if t.Quiet.Open() {
		c.mu.Lock()
		mine := c.quiet.turns.Phase == calmline.On && c.quiet.turns.Thread == thread
		if mine {
			c.quiet.ran = true
		}
		c.mu.Unlock()
		if mine {
			return c.finish("given back", false), true
		}
		// Fyr restarted in it and has not looked since.
		report := "Fyr restarted in the quiet turn and could not look the whole time: measure again if it matters."
		if _, err := c.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindQuietEnd, Thread: thread, Args: core.QuietEndArgs{Report: report, Disturbed: true}}); err != nil {
			log.Printf("calm line: quiet end %s: %v", thread, err)
		}
		return report, true
	}
	return t.Quiet.Report, true
}

// tickTurn moves the turn that clears or runs on, before the line is read. It
// says whether one still does.
func (c *CalmLine) tickTurn(l look) bool {
	c.mu.Lock()
	q := &c.quiet
	if q.turns.Phase == calmline.None && l.open != "" {
		// it ran when Fyr stopped.
		q.turns.Restore(l.open, l.turn.From, l.turn.Until)
		q.noise = []noise{{l.turn.From, l.now, "Fyr restarted and could not look the whole time"}}
		q.seen, q.used, q.cpuOK, q.loud, q.blind, q.ran, q.plug = time.Time{}, nil, false, 0, false, true, l.plug
		c.holdLocked(l, l.turn.Until)
	}
	if q.turns.Phase != calmline.On {
		on := q.turns.Phase != calmline.None
		c.mu.Unlock()
		return on
	}
	c.watchLocked(l)
	c.letPassLocked()
	noisy, ran, from, until := len(q.noise) > 0, q.ran, q.turns.From, q.turns.Until
	c.mu.Unlock()
	switch {
	case l.gone:
		c.finish("the thread settled or was put on hold", false)
	case !l.now.Before(until):
		c.finish("its time is up", l.works || noisy || !ran)
	case !l.works && l.now.Sub(from) >= calmline.StartGrace:
		c.finish("its run ended", noisy || !ran)
	default:
		c.fill() // a job the owner let pass goes now
		return true
	}
	return false
}

// holdLocked publishes the hold for the turn's thread, until then at the
// latest.
func (c *CalmLine) holdLocked(l look, until time.Time) {
	th := c.quiet.turns.Thread
	why := l.title(th) + " has the computer quiet until " + until.Local().Format("15:04")
	if c.quiet.turns.Phase == calmline.Clear {
		why = l.title(th) + " gets the computer quiet next, until " + until.Local().Format("15:04") + " at the latest"
	}
	c.quiet.hold.Store(&quietHold{thread: th, why: why, pass: c.passLocked()})
}

// tickClear moves a clearing on: the quiet is given once the computer is
// calm, or let go when it does not become so. e is the turn's entry, false
// when it left the line.
func (c *CalmLine) tickClear(l look, e calmline.Entry, inLine bool) {
	c.mu.Lock()
	q := &c.quiet
	switch {
	case !inLine:
		q.turns.End(l.now)
		log.Printf("calm line: quiet thread=%s left the line while the computer cleared", e.Thread)
	case q.turns.Ready(e, l.jobs(e.Thread, nil), q.since, l.now):
		cleared, calmFor := l.now.Sub(q.turns.From), l.now.Sub(q.since)
		until := q.turns.Give(e.Need, l.now)
		q.noise, q.seen, q.used, q.cpuOK, q.loud, q.blind, q.ran, q.plug = nil, l.now, l.used, false, 0, false, false, l.plug
		c.holdLocked(l, until)
		c.mu.Unlock()
		c.give(e, calmFor, until, cleared, l)
		return
	case q.turns.GaveUp(l.now):
		log.Printf("calm line: quiet thread=%s not given: the computer did not become calm in time; %d heavy jobs of others run, %s", e.Thread, len(l.others(e.Thread)), l.busy)
	default:
		c.letPassLocked()
		c.mu.Unlock()
		return
	}
	c.releaseLocked()
	c.mu.Unlock()
	c.fill()
}

// give tells the thread that the computer is quiet for it.
func (c *CalmLine) give(e calmline.Entry, calmFor time.Duration, until time.Time, cleared time.Duration, l look) {
	f := core.HostCalmFact{At: l.now, For: calmFor.Milliseconds(), Kind: core.CalmQuiet, Until: &until}
	_, err := c.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindHostCalm, Thread: e.Thread, Args: f})
	if t, ok := c.e.Thread(e.Thread); err != nil || !ok || !t.Quiet.Open() {
		log.Printf("calm line: quiet %s not taken: %v", e.Thread, err)
		c.mu.Lock()
		c.quiet.turns.End(l.now)
		c.releaseLocked()
		c.mu.Unlock()
		c.fill()
		return
	}
	log.Printf("calm line: quiet thread=%s until %s after %s in the line, %s of it to clear; %d heavy jobs wait", e.Thread, until.Local().Format("15:04:05"), l.now.Sub(e.Since).Round(time.Second), cleared.Round(time.Second), len(l.snap.Waiting))
	c.fill() // the queue's reason now says until when
}
