package engine

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/calmline"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// CalmLine is the host's calm line (V0.watch-host-idle, V0.calm-line): on each tick the
// engine reads whether the host is calm (guard.HostCalm, over the signals
// admission reads and the heavy-job queue) and since when, the power and the
// starts whose work runs, and asks the line (internal/calmline) which waiting
// thread goes next. That one thread is granted the spell (core.KindHostCalm)
// and its watch fires; the spell then starts again. Nothing of the line is
// stored: the waits, the starts' grants and an open quiet turn are on the
// threads, and after a restart only the spell is measured again.
type CalmLine struct {
	// Plugged says the host does not run on battery (true for a host without
	// one); set by the wiring, nil is plugged in.
	Plugged func() bool
	// Cores is the host's cores; 0 reads them.
	Cores int
	e     *Engine

	mu    sync.Mutex
	quiet quietTurn         // the turn that clears or runs now (quietturn.go)
	since time.Time         // zero while the host is not calm
	busy  string            // why it is not calm
	wake  time.Time         // the last grant
	why   map[string]string // by thread and kind: why it waits
	place map[string]string // by thread and kind: "2 of 3"
}

func newCalmLine(e *Engine) *CalmLine { return &CalmLine{e: e} }

// observe takes one reading and returns what the line reads of it.
func (c *CalmLine) observe(calm bool, busy string, now time.Time) calmline.Host {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !calm:
		c.since, c.busy = time.Time{}, busy
	case c.since.IsZero():
		c.since, c.busy = now, ""
	}
	return calmline.Host{CalmSince: c.since, Busy: c.busy, LastWake: c.wake}
}

// granted starts the spell again after a grant at now.
func (c *CalmLine) granted(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wake, c.since = now, now
}

// told logs why each entry waits when it changed.
func (c *CalmLine) told(es []calmline.Entry, why []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	next, place := make(map[string]string, len(es)), make(map[string]string, len(es))
	for i, e := range es {
		k := e.Thread + " " + string(e.Kind)
		// the busy reading moves on every tick: the log takes its kind only.
		was, _, _ := strings.Cut(c.why[k], ":")
		place[k] = fmt.Sprintf("%d of %d", i+1, len(es))
		if w, _, _ := strings.Cut(why[i], ":"); was != w && w != "" {
			log.Printf("calm line: %s waits, place %s: %s", strings.TrimSpace(k), place[k], why[i])
		}
		next[k] = why[i]
	}
	c.why, c.place = next, place
}

// Waits is where thread stands in the line and why it waits, for its agent;
// "" when it does not wait, or the line was not looked at yet.
func (c *CalmLine) Waits(thread string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, k := range []calmline.Kind{calmline.Quiet, calmline.Start, ""} {
		key := thread + " " + string(k)
		if c.place[key] == "" || c.why[key] == "" {
			continue
		}
		what := map[calmline.Kind]string{calmline.Quiet: "quiet turn", calmline.Start: "start", "": "wait"}[k]
		out = append(out, fmt.Sprintf("Your %s is number %s in the line for a calm computer. It waits: %s.", what, c.place[key], c.why[key]))
	}
	return strings.Join(out, " ")
}

// startsRunning counts the starts whose work runs now: for each start the
// line gave, the thread itself or a thread it started since, with a live run
// or a background job. A thread that waits (for CI, for the owner) makes no
// load and does not count.
func startsRunning(threads map[string]*core.Thread, now time.Time) int {
	type start struct {
		thread string
		at     time.Time
	}
	open := map[start]bool{}
	// startOf is the latest start of thread given at or before at.
	startOf := func(t *core.Thread, at time.Time) (start, bool) {
		if t.HostCalm == nil {
			return start{}, false
		}
		for _, s := range slices.Backward(t.HostCalm.Starts) {
			if !s.After(at) {
				return start{t.ID, s}, now.Sub(s) < calmline.StartMax
			}
		}
		return start{}, false
	}
	for _, t := range threads {
		if s, ok := startOf(t, now); ok && now.Sub(s.at) < calmline.StartGrace {
			open[s] = true
		}
		if !works(t) {
			continue
		}
		// up the chain of who started whom, to the start it came from.
		at := now
		for x, n := t, 0; x != nil && n < 20; x, n = threads[x.Parent], n+1 {
			if s, ok := startOf(x, at); ok {
				open[s] = true
				break
			}
			at = x.CreatedAt
		}
	}
	return len(open)
}

// read is what one tick reads of the threads and the host.
func (c *CalmLine) read() (look, []calmline.Entry, int) {
	e := c.e
	l := look{now: e.Now(), titles: map[string]string{}, plug: c.Plugged == nil || c.Plugged()}
	if e.Slots != nil {
		l.snap = e.Slots.View()
	}
	c.mu.Lock()
	me := c.quiet.turns.Thread
	c.mu.Unlock()
	var es []calmline.Entry
	starts := 0
	e.mu.Lock()
	for id, t := range e.threads {
		for _, w := range core.HostIdleWaits(t) {
			es = append(es, calmline.Entry{Thread: id, Kind: calmline.Kind(w.For), Calm: time.Duration(w.Ms) * time.Millisecond, Since: w.Since, OnBattery: w.OnBattery, Need: time.Duration(w.Minutes) * time.Minute})
			l.titles[id] = t.Title
		}
		if t.Quiet.Open() && (l.open == "" || id == me) {
			l.open, l.turn = id, t.Quiet
		}
	}
	if me == "" {
		me = l.open
	}
	if t := e.threads[me]; t != nil {
		l.works = works(t) || t.Quiet.Open() && began(t, t.Quiet.From)
		l.gone = t.Settle.At != nil || t.ArchivedAt != nil || t.Hold != nil
		l.titles[me] = t.Title
	} else {
		l.gone = true
	}
	for _, h := range l.snap.Held {
		if t := e.threads[h.Owner]; t != nil {
			l.titles[h.Owner] = t.Title
		}
	}
	for _, u := range l.snap.Undeclared {
		if t := e.threads[u.Thread]; t != nil {
			l.titles[u.Thread] = t.Title
		}
	}
	if len(es) > 0 {
		starts = startsRunning(e.threads, l.now)
	}
	e.mu.Unlock()
	if e.SlotSignals != nil && (me != "" || len(es) > 0) {
		l.sig, l.sigOK = e.SlotSignals(), true
	}
	if me != "" && e.ThreadCPUTime != nil {
		l.cpu, l.cpuOK = e.ThreadCPUTime(me)
	}
	stopped := e.allFrozen() || e.Sleep.HoldWhy() != ""
	if l.sigOK {
		l.calm, l.busy = guard.HostCalm(l.sig, resource.Snapshot{})
	}
	if stopped {
		l.calm, l.busy = false, "the heavy work is frozen"
	}
	l.left = func(h resource.Holder) (time.Duration, bool) {
		if stopped || e.Slots.Wall == nil {
			return 0, false
		}
		d := e.Slots.Wall(h) - l.now.Sub(h.Since)
		return max(0, d), d > 0 // past its usual time: no telling
	}
	return l, es, starts
}

// tick runs the line once; the engine's tick calls it.
func (c *CalmLine) tick() {
	l, es, starts := c.read()
	e, now := c.e, l.now
	c.tickTurn(l)
	if len(es) == 0 || !l.sigOK {
		// nothing waits, or nothing measures: the spell starts when one does.
		c.told(nil, nil)
		c.observe(false, "", now)
		c.observeQuiet(false, now)
		c.mu.Lock()
		clears := c.quiet.turns.Phase == calmline.Clear
		th := c.quiet.turns.Thread
		c.mu.Unlock()
		if clears {
			c.tickClear(l, calmline.Entry{Thread: th}, false)
		}
		return
	}
	calm, busy := guard.HostCalm(l.sig, l.snap)
	h := c.observe(calm, busy, now)
	h.Starts, h.Plugged = starts, l.plug
	since := c.observeQuiet(l.calm, now)
	calmline.Order(es)

	c.mu.Lock()
	clearing := ""
	if c.quiet.turns.Phase == calmline.Clear {
		clearing = c.quiet.turns.Thread
	}
	c.mu.Unlock()
	if clearing != "" {
		i := slices.IndexFunc(es, func(x calmline.Entry) bool { return x.Thread == clearing && x.Kind == calmline.Quiet })
		if i < 0 {
			c.tickClear(l, calmline.Entry{Thread: clearing}, false)
		} else {
			c.tickClear(l, es[i], true)
		}
	}

	c.mu.Lock()
	if p := c.quiet.hold.Load(); p != nil {
		h.Quiet = p.why
	}
	turns, pass := c.quiet.turns, c.passLocked()
	c.mu.Unlock()
	if turns.Phase == calmline.On { // it has its turn: it waits no more
		es = slices.DeleteFunc(es, func(x calmline.Entry) bool { return x.Kind == calmline.Quiet && x.Thread == turns.Thread })
	}
	qh := h
	qh.Busy = l.busy
	i, why := calmline.Pick(es, h, func(x calmline.Entry) string {
		if turns.Phase == calmline.Clear && turns.Thread == x.Thread {
			return "the computer is on its way to calm for it"
		}
		if h.Quiet != "" {
			return h.Quiet
		}
		return turns.Waits(x, qh, l.jobs(x.Thread, pass), since, now)
	}, now)
	c.told(es, why)
	if i < 0 {
		return
	}
	if es[i].Kind == calmline.Quiet {
		c.mu.Lock()
		c.quiet.turns.Begin(es[i], now)
		c.holdLocked(l, c.quiet.turns.Until.Add(es[i].Need))
		c.mu.Unlock()
		log.Printf("calm line: clears the computer for quiet thread=%s; %d heavy jobs of others run, %d wait", es[i].Thread, len(l.others(es[i].Thread)), len(l.snap.Waiting))
		c.tickClear(l, es[i], true) // at once on a computer that is calm already
		return
	}
	f := core.HostCalmFact{At: now, For: now.Sub(h.CalmSince).Milliseconds(), Kind: string(es[i].Kind)}
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindHostCalm, Thread: es[i].Thread, Args: f}); err != nil {
		log.Printf("host calm %s: %v", es[i].Thread, err)
		return
	}
	log.Printf("calm line: woke %s %s after %s; %d others wait", es[i].Thread, es[i].Kind, now.Sub(es[i].Since).Round(time.Second), len(es)-1)
	c.granted(now)
}

// observeQuiet is since when the host is calm but for the jobs that wait and
// the heavy jobs that run, which a quiet turn counts itself.
func (c *CalmLine) observeQuiet(calm bool, now time.Time) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !calm:
		c.quiet.since = time.Time{}
	case c.quiet.since.IsZero():
		c.quiet.since = now
	}
	return c.quiet.since
}
