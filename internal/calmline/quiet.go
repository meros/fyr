package calmline

import (
	"fmt"
	"time"
)

// A quiet turn (V0.quiet-turns) is a few minutes in which the computer stays
// calm for one thread, to measure or to record. Turns is its state: first the
// line clears (new heavy jobs of others wait and the running ones end), then
// the thread has the quiet. Both parts hold other threads' heavy jobs, so
// both are bounded, one by one and together over an hour.

const (
	// Quiet wants the computer calm for a bounded time (Entry.Need).
	Quiet Kind = "quiet"

	// QuietDefault and QuietMax are how long a turn lasts.
	QuietDefault = 5 * time.Minute
	QuietMax     = 10 * time.Minute
	// ClearMax is how long the line waits for the running jobs to end.
	ClearMax = 5 * time.Minute
	// HoldMax is the most of any HoldWindow in which jobs are held.
	HoldMax    = 15 * time.Minute
	HoldWindow = time.Hour
	// ClearRest is how long the line leaves a computer alone that did not
	// become calm in ClearMax.
	ClearRest = 10 * time.Minute
	// QuietAhead is how much longer a quiet counts as having waited: short
	// turns go before starts, and a start that has waited this much longer
	// goes first after all.
	QuietAhead = time.Hour
	// Lost is a gap between two looks after which the time between them
	// counts as not watched.
	Lost = time.Minute
)

// Phase is where a turn is.
type Phase string

const (
	None  Phase = ""
	Clear Phase = "clear"
	On    Phase = "on"
)

type span struct{ from, to time.Time }

// Turns is the host's quiet turns: the one that clears or runs now, and how
// long jobs were held lately. The zero value is none.
type Turns struct {
	Phase  Phase
	Thread string
	From   time.Time
	Until  time.Time // the end of On; of Clear, when it gives up
	held   []span
	rest   time.Time // no clearing before this
}

// Jobs is what a turn reads of the host's heavy jobs.
type Jobs struct {
	// Others is how many heavy jobs of other threads run now.
	Others int
	// Left is when the last of them should have ended, by what Fyr learned
	// of them; Known is false when one gives no such time.
	Left  time.Duration
	Known bool
	// First: Fyr's own work or a job the owner moved first waits.
	First bool
}

// used is how long jobs were held within the HoldWindow before now.
func (t *Turns) used(now time.Time) time.Duration {
	from, sum, keep := now.Add(-HoldWindow), time.Duration(0), []span(nil) // a new list: a copy of t may share the old one
	for _, s := range t.held {
		if !s.to.After(from) {
			continue
		}
		keep = append(keep, s)
		a := s.from
		if a.Before(from) {
			a = from
		}
		sum += s.to.Sub(a)
	}
	t.held = keep
	return sum
}

// free is when need of quiet fits HoldMax again, now when it does already.
func (t *Turns) free(need time.Duration, now time.Time) time.Time {
	for at := now; ; at = at.Add(time.Minute) {
		u := *t
		u.held = append([]span(nil), t.held...)
		if u.used(at)+need <= HoldMax {
			return at
		}
	}
}

// Waits is why e, a Quiet, cannot begin to clear the computer now, "" when it
// can. calmSince is since when the host is calm but for the jobs that wait.
func (t *Turns) Waits(e Entry, h Host, j Jobs, calmSince time.Time, now time.Time) string {
	switch {
	case !e.OnBattery && !h.Plugged:
		return "the computer runs on battery; it goes on with the charger"
	case t.Phase != None:
		return "another thread has the quiet"
	case now.Before(t.rest):
		return "quiet rests for a while; the next try is at " + t.rest.Local().Format("15:04")
	}
	if at := t.free(e.Need, now); at.After(now) {
		return "the quiet time of this hour is used; the next turn is at " + at.Local().Format("15:04")
	}
	switch {
	case j.First:
		return "a job that goes first waits"
	case j.Others == 0 && calmSince.IsZero():
		return "the computer is busy: " + h.Busy
	case j.Others > 0 && !j.Known:
		return "a heavy job runs, and Fyr cannot tell when it ends"
	case j.Others > 0 && j.Left > t.clearFor(e, now):
		return fmt.Sprintf("the running heavy jobs need about %d min more", int(j.Left.Round(time.Minute)/time.Minute))
	}
	return ""
}

// clearFor is how long the line may clear for e: ClearMax, less when the
// turn and the clearing together would pass HoldMax.
func (t *Turns) clearFor(e Entry, now time.Time) time.Duration {
	return min(ClearMax, HoldMax-e.Need-t.used(now))
}

// Begin starts to clear the computer for e.
func (t *Turns) Begin(e Entry, now time.Time) {
	// an exact fit still gets the spell the turn needs before it.
	t.Phase, t.Thread, t.From, t.Until = Clear, e.Thread, now, now.Add(max(t.clearFor(e, now), e.Calm+30*time.Second))
}

// Ready says the computer that is cleared for e is calm: no job of another
// thread runs, and the host has been calm for as long as e asks.
func (t *Turns) Ready(e Entry, j Jobs, calmSince, now time.Time) bool {
	return t.Phase == Clear && j.Others == 0 && !calmSince.IsZero() && now.Sub(calmSince) >= e.Calm
}

// Give turns the clearing into the quiet turn, until its end.
func (t *Turns) Give(need time.Duration, now time.Time) time.Time {
	t.hold(now)
	t.Phase, t.From, t.Until = On, now, now.Add(need)
	return t.Until
}

// Restore is a turn that ran when Fyr stopped.
func (t *Turns) Restore(thread string, from, until time.Time) {
	*t = Turns{Phase: On, Thread: thread, From: from, Until: until}
}

// GaveUp ends a clearing that found no calm in its time; true when it did.
func (t *Turns) GaveUp(now time.Time) bool {
	if t.Phase != Clear || now.Before(t.Until) {
		return false
	}
	t.Stop(now)
	return true
}

// Stop ends what clears or runs now, and leaves the computer alone for a
// while.
func (t *Turns) Stop(now time.Time) {
	t.End(now)
	t.rest = now.Add(ClearRest)
}

// End ends what clears or runs now.
func (t *Turns) End(now time.Time) {
	t.hold(now)
	t.Phase, t.Thread, t.From, t.Until = None, "", time.Time{}, time.Time{}
}

func (t *Turns) hold(now time.Time) {
	if t.Phase != None && now.After(t.From) {
		t.held = append(t.held, span{t.From, now})
	}
}
