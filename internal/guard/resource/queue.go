package resource

import (
	"math"
	"slices"
	"time"
)

// The host's one queue of heavy jobs (V0.heavy-queue): every thread whose
// heavy job waits for, runs under or was stopped by Fyr's heavy-job management
// is one entry with one state, in one order. The engine builds it from the
// pool, the gate's hold, the killed jobs and the guard's frozen work each time
// it is read; it keeps no state of its own.

// QueueState is where a thread's heavy job is.
type QueueState string

const (
	// QueueQueued: the pool has no room for it yet.
	QueueQueued QueueState = "queued"
	// QueueHeld: memory is short, so the gate holds the command.
	QueueHeld QueueState = "held"
	// QueueTurn: memory recovered and the gate lets its held commands go one
	// at a time; this one waits its turn.
	QueueTurn QueueState = "turn"
	// QueueKilled: Fyr killed the job to free memory; it runs again when
	// memory has recovered.
	QueueKilled QueueState = "killed"
	// QueueRunning: admitted and running.
	QueueRunning QueueState = "running"
	// QueuePaused: the memory guard froze it.
	QueuePaused QueueState = "paused"
	// QueueUnadmitted: heavy work runs that Fyr did not admit.
	QueueUnadmitted QueueState = "unadmitted"
)

// Waiting says the job has not run (or runs again later): the owner may move
// it to the front or cancel it, and its thread is waiting, never finished.
func (s QueueState) Waiting() bool {
	return s == QueueQueued || s == QueueHeld || s == QueueTurn || s == QueueKilled
}

// QueueEntry is one thread's heavy job in the host's queue.
type QueueEntry struct {
	Thread string     `json:"thread"`
	State  QueueState `json:"state"`
	// Class is the heavy class ("make test"); Command the command line of
	// undeclared work, which has no class.
	Class   string `json:"class,omitempty"`
	Command string `json:"command,omitempty"`
	// Why is why it waits or stopped, one clause.
	Why string `json:"why,omitempty"`
	// Place is its place among the waiting entries, from 1; 0 when it does
	// not wait.
	Place int       `json:"place,omitempty"`
	Since time.Time `json:"since"`
	// WallSec is its class's learned wall time (p90), WaitSec the estimated
	// seconds until it starts; 0 when not known.
	WallSec float64 `json:"wallSec,omitempty"`
	WaitSec float64 `json:"waitSec,omitempty"`
	// Mem is the thread's memory now, for a job that runs or is paused.
	Mem uint64 `json:"mem,omitempty"`
	// Front: the owner pressed Run now on it.
	Front bool `json:"front,omitempty"`
	// InCall: the agent's tool call is still open, waiting for it.
	InCall bool `json:"inCall,omitempty"`
	// Priority: Fyr's own tests (the deploy's, the updater's) go first.
	Priority bool `json:"priority,omitempty"`
	// Late: Fyr admitted it after it had started, when the detector flagged
	// it and the host had room (V0.late-admission).
	Late bool `json:"late,omitempty"`

	// Rank is the thread's project priority, FrontSeq the order of the
	// owner's Run now presses (later is first); both order the merge.
	Rank     int    `json:"-"`
	FrontSeq uint64 `json:"-"`
}

// queueBefore says waiting entry a goes before b when they come from two
// lists: Fyr's own tests, then the owner's Run now (the latest press first),
// then the higher project priority, then the one that has waited longest.
func queueBefore(a, b QueueEntry) bool {
	if a.Priority != b.Priority {
		return a.Priority
	}
	if a.Front != b.Front {
		return a.Front
	}
	if a.Front && a.FrontSeq != b.FrontSeq {
		return a.FrontSeq > b.FrontSeq
	}
	if a.Rank != b.Rank {
		return a.Rank > b.Rank
	}
	return a.Since.Before(b.Since)
}

// MergeQueue is the one order of the waiting entries of several lists, each
// already in its own order (the pool's queue, the gate's hold): each list keeps
// its order, and the lists are interleaved by queueBefore. Places are set
// from 1.
func MergeQueue(lists ...[]QueueEntry) []QueueEntry {
	var out []QueueEntry
	heads := make([]int, len(lists))
	for {
		best := -1
		for i, l := range lists {
			if heads[i] >= len(l) {
				continue
			}
			if best < 0 || queueBefore(l[heads[i]], lists[best][heads[best]]) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		e := lists[best][heads[best]]
		heads[best]++
		e.Place = len(out) + 1
		out = append(out, e)
	}
	return out
}

// EstimateWaits sets each entry's WallSec from wall (a class's learned wall
// time in seconds, 0 when not learned) and each waiting entry's WaitSec: the
// running jobs end after their wall time, and the waiting ones start in their
// order on the first of lanes to come free. An entry the gate holds for
// memory has no estimate (memory decides, not time), and neither has any
// behind it or behind one whose wall time is not known. q is in its order:
// the running entries, then the waiting ones by place.
func EstimateWaits(q []QueueEntry, wall func(class string) float64, lanes int, now time.Time) {
	free := []float64{}
	known := true
	for i := range q {
		e := &q[i]
		if e.Class != "" {
			e.WallSec = math.Round(wall(e.Class))
		}
		if e.State != QueueRunning {
			continue
		}
		if e.WallSec <= 0 {
			known = false
			continue
		}
		free = append(free, max(0, e.WallSec-now.Sub(e.Since).Seconds()))
	}
	for len(free) < max(1, lanes) {
		free = append(free, 0)
	}
	slices.Sort(free)
	for i := range q {
		e := &q[i]
		if !e.State.Waiting() {
			continue
		}
		if e.State == QueueHeld || e.State == QueueKilled || e.WallSec <= 0 {
			known = false
		}
		if !known {
			continue
		}
		// the first lane to come free takes it
		e.WaitSec = math.Round(free[0])
		free[0] += e.WallSec
		slices.Sort(free)
	}
}
