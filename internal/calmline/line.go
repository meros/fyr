// Package calmline is the host's one line of work that waits for a calm
// computer (V0.calm-line): who goes next, and why each other entry waits. It
// is pure: the engine reads the threads' watches, the host's signals and the
// power, asks Pick on each tick, and wakes the entry it names.
package calmline

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Kind is what an entry wants of the calm.
type Kind string

const (
	// Any is a hostIdle watch without `for` (V0.watch-host-idle): it is woken
	// on a calm host, whatever the power and however many starts run.
	Any Kind = ""
	// Start begins work that makes load.
	Start Kind = "start"
)

const (
	// Gap is the least time between two wakes: the work the first starts
	// shows in the signals before the next is woken.
	Gap = 3 * time.Minute
	// MaxStarts is how many starts may run at once on the host, whichever
	// threads they come from.
	MaxStarts = 2
	// StartGrace is how long a start counts before its thread's run is seen.
	StartGrace = 2 * time.Minute
	// StartMax is how long a start counts at the most, so that work that
	// never ends cannot stop the line.
	StartMax = 2 * time.Hour
)

// Entry is one thread's wait in the line.
type Entry struct {
	Thread    string
	Kind      Kind
	Calm      time.Duration // how long the host must have been calm
	Since     time.Time     // when it began to wait
	OnBattery bool          // a Start or a Quiet that need not wait for the charger
	Need      time.Duration // how long a Quiet lasts
	First     time.Time     // when the owner moved it first, zero for never
}

// rank is when e counts as having begun to wait.
func (e Entry) rank() time.Time {
	if e.Kind == Quiet {
		return e.Since.Add(-QuietAhead)
	}
	return e.Since
}

// Host is what the line reads of the host now.
type Host struct {
	CalmSince time.Time // zero while the host is not calm
	Busy      string    // why it is not calm, in a few words
	Plugged   bool
	Starts    int       // the starts whose work runs now
	Quiet     string    // who has or gets the quiet now, "" for nobody
	LastWake  time.Time // the last entry woken
}

// Order sorts the line: what the owner moved first (the latest press first),
// then the longest wait, where a Quiet counts as having waited QuietAhead
// longer.
func Order(es []Entry) {
	slices.SortFunc(es, func(a, b Entry) int {
		if c := b.First.Compare(a.First); c != 0 {
			return c
		}
		if c := a.rank().Compare(b.rank()); c != 0 {
			return c
		}
		if c := strings.Compare(a.Thread, b.Thread); c != 0 {
			return c
		}
		return strings.Compare(string(a.Kind), string(b.Kind))
	})
}

// Pick is the index in es, already in order, of the entry to go now, -1 for
// none, and why each entry waits ("" for the one to go). An entry that waits
// for something of its own (the charger, the starts) holds nobody behind it.
// quiet is why a Quiet cannot begin now (Turns.Waits).
func Pick(es []Entry, h Host, quiet func(Entry) string, now time.Time) (int, []string) {
	next, why := -1, make([]string, len(es))
	for i, e := range es {
		if e.Kind == Quiet {
			why[i] = quiet(e)
		} else {
			why[i] = waits(e, h, now)
		}
		if why[i] != "" {
			continue
		}
		if next < 0 {
			next = i
		} else {
			why[i] = "another thread goes first"
		}
	}
	return next, why
}

func waits(e Entry, h Host, now time.Time) string {
	switch {
	case h.Quiet != "":
		return h.Quiet
	case e.Kind == Start && !e.OnBattery && !h.Plugged:
		return "the computer runs on battery; it goes on with the charger"
	case e.Kind == Start && h.Starts >= MaxStarts:
		return fmt.Sprintf("%d of %d threads already started work here", h.Starts, MaxStarts)
	case h.CalmSince.IsZero():
		return "the computer is busy: " + h.Busy
	case !h.LastWake.IsZero() && now.Sub(h.LastWake) < Gap:
		return "another thread was just woken"
	case now.Sub(h.CalmSince) < e.Calm:
		return "the computer has not been calm long enough yet"
	}
	return ""
}

// State is where an entry of the owner's view is.
type State string

const (
	Waiting  State = "waiting"
	Clearing State = "clearing" // the running heavy jobs end for it
	HasQuiet State = "quiet"    // it has the computer quiet now
)

// View is one entry as the owner sees it (GET /api/load's calm).
type View struct {
	Thread string `json:"thread"`
	Kind   Kind   `json:"kind,omitempty"`
	State  State  `json:"state"`
	// Place is its place among the waiting ones, from 1; 0 when it does not
	// wait.
	Place int       `json:"place,omitempty"`
	Since time.Time `json:"since"`
	// Until is when a quiet ends, or a clearing at the latest.
	Until *time.Time `json:"until,omitempty"`
	// Minutes is how long a Quiet lasts.
	Minutes int    `json:"minutes,omitempty"`
	Why     string `json:"why,omitempty"`
	First   bool   `json:"first,omitempty"` // the owner moved it first
	// Held is how many heavy jobs wait for this quiet.
	Held int `json:"held,omitempty"`
}
