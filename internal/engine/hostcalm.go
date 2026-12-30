package engine

import (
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
// stored: the waits and the starts' grants are on the threads, and after a
// restart only the spell is measured again.
type CalmLine struct {
	// Plugged says the host does not run on battery (true for a host without
	// one); set by the wiring, nil is plugged in.
	Plugged func() bool
	e       *Engine

	mu    sync.Mutex
	since time.Time         // zero while the host is not calm
	busy  string            // why it is not calm
	wake  time.Time         // the last grant
	why   map[string]string // by thread and kind: why it waits, as last logged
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
	next := make(map[string]string, len(es))
	for i, e := range es {
		k, w := e.Thread+" "+string(e.Kind), why[i]
		// the busy reading moves on every tick: the log takes its kind only.
		w, _, _ = strings.Cut(w, ":")
		if c.why[k] != w && w != "" {
			log.Printf("calm line: %s waits, place %d of %d: %s", strings.TrimSpace(k), i+1, len(es), why[i])
		}
		next[k] = w
	}
	c.why = next
}

// startsRunning counts the starts whose work runs now: for each start the
// line gave, the thread itself or a thread it started since, with a live run
// or a background job. A thread that waits (for CI, for the owner) makes no
// load and does not count.
func startsRunning(threads map[string]*core.Thread, now time.Time) int {
	works := func(t *core.Thread) bool { return t.Running || t.Starting != nil || t.RunsAdmittedWork() }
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

// tick runs the line once; the engine's tick calls it.
func (c *CalmLine) tick() {
	e := c.e
	now := e.Now()
	var es []calmline.Entry
	e.mu.Lock()
	for id, t := range e.threads {
		for _, w := range core.HostIdleWaits(t) {
			es = append(es, calmline.Entry{Thread: id, Kind: calmline.Kind(w.For), Calm: time.Duration(w.Ms) * time.Millisecond, Since: w.Since, OnBattery: w.OnBattery})
		}
	}
	starts := 0
	if len(es) > 0 {
		starts = startsRunning(e.threads, now)
	}
	e.mu.Unlock()
	if len(es) == 0 || e.SlotSignals == nil {
		// nothing waits, or nothing measures: the spell starts when one does.
		c.observe(false, "", now)
		return
	}
	var snap resource.Snapshot
	if e.Slots != nil {
		snap = e.Slots.View()
	}
	calm, busy := guard.HostCalm(e.SlotSignals(), snap)
	h := c.observe(calm, busy, now)
	h.Starts, h.Plugged = starts, c.Plugged == nil || c.Plugged()
	calmline.Order(es)
	i, why := calmline.Pick(es, h, now)
	c.told(es, why)
	if i < 0 {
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
