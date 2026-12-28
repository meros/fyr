package engine

import (
	"log"
	"sort"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// The calm-host watch's clock (V0.watch-host-idle): on each tick the engine
// reads whether the host is calm (guard.HostCalm, over the signals admission
// reads and the heavy-job queue) and since when. When the host has been calm
// for as long as the longest-waiting thread's hostIdle watch asks, that one
// thread is granted the spell (core.KindHostCalm) and its watch fires. The
// spell then starts again: the next thread waits a whole spell from that
// grant, and at least HostCalmGap, so the work the first starts shows in the
// signals before anyone else is woken. Nothing of it is stored: after a
// restart the spell is measured again, and the watches are on the threads.

// HostCalmGap is the least time between two grants.
const HostCalmGap = 3 * time.Minute

type hostCalmClock struct {
	mu    sync.Mutex
	since time.Time // zero while the host is not calm
	why   string    // why it is not calm, for the log on a change
	grant time.Time // the last grant
}

// observe takes one reading; it returns since when the host is calm, zero
// when it is not.
func (c *hostCalmClock) observe(calm bool, why string, now time.Time) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !calm:
		c.since, c.why = time.Time{}, why
	case c.since.IsZero():
		c.since, c.why = now, ""
	}
	return c.since
}

// due says a thread asking for ms of calm may be granted now.
func (c *hostCalmClock) due(ms int64, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.since.IsZero() || (!c.grant.IsZero() && now.Sub(c.grant) < HostCalmGap) {
		return false
	}
	return now.Sub(c.since) >= time.Duration(ms)*time.Millisecond
}

// granted starts the spell again after a grant at now.
func (c *hostCalmClock) granted(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.grant, c.since = now, now
}

// calmFor is how long the host has been calm at now (0 when it is not).
func (c *hostCalmClock) calmFor(now time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.since.IsZero() {
		return 0
	}
	return now.Sub(c.since)
}

// tick runs the calm-host clock once on e; the engine's tick calls it.
func (c *hostCalmClock) tick(e *Engine) {
	now := e.Now()
	type waiter struct {
		id string
		w  core.HostIdleWait
	}
	var ws []waiter
	e.mu.Lock()
	for id, t := range e.threads {
		if w, ok := core.HostIdleWaitOf(t); ok {
			ws = append(ws, waiter{id, w})
		}
	}
	e.mu.Unlock()
	if len(ws) == 0 || e.SlotSignals == nil {
		// nothing waits, or nothing measures: the spell starts when one does.
		c.observe(false, "", now)
		return
	}
	var snap resource.Snapshot
	if e.Slots != nil {
		snap = e.Slots.View()
	}
	calm, why := guard.HostCalm(e.SlotSignals(), snap)
	c.observe(calm, why, now)
	// the longest-waiting thread whose spell is long enough goes first.
	sort.Slice(ws, func(i, j int) bool {
		if !ws[i].w.Since.Equal(ws[j].w.Since) {
			return ws[i].w.Since.Before(ws[j].w.Since)
		}
		return ws[i].id < ws[j].id
	})
	for _, x := range ws {
		if !c.due(x.w.Ms, now) {
			continue
		}
		f := core.HostCalmFact{At: now, For: c.calmFor(now).Milliseconds()}
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindHostCalm, Thread: x.id, Args: f}); err != nil {
			log.Printf("host calm %s: %v", x.id, err)
			continue
		}
		c.granted(now)
		return // one at a time
	}
}
