package hostload

import (
	"sync"
	"time"
)

// V0.thread-load-header: each thread's CPU and memory over the last ten
// minutes, kept by the host so the thread header's sparklines are whole after
// a reload and on a phone that just opened the thread.

// HistoryEvery is one point of a thread's history; HistoryKeep how many.
const (
	HistoryEvery = 15 * time.Second
	HistoryKeep  = 40 // 10 minutes
)

// LoadPoint is one point of a thread's history: its mean CPU in cores over
// the point's reads (nil when none had a CPU figure) and its memory at the
// last of them.
type LoadPoint struct {
	At     time.Time `json:"at"`
	CPU    *float64  `json:"cpu,omitempty"`
	Memory uint64    `json:"memory"`
}

type histRing struct {
	points []LoadPoint // oldest first, at most HistoryKeep
	// the point being filled: its start, its CPU sum and count, its memory
	open   time.Time
	cpuSum float64
	cpuN   int
	mem    uint64
	seen   time.Time
}

// loadHistory is every thread's ring; the sampler's Tick feeds it.
type loadHistory struct {
	mu    sync.Mutex
	rings map[string]*histRing
}

// add takes one read of the threads at now: a thread's open point closes once
// it spans HistoryEvery, and a thread not read for HistoryKeep points is
// forgotten.
func (h *loadHistory) add(threads []ThreadLoad, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rings == nil {
		h.rings = map[string]*histRing{}
	}
	for _, t := range threads {
		r := h.rings[t.ID]
		if r == nil {
			r = &histRing{open: now}
			h.rings[t.ID] = r
		}
		if t.CPU != nil {
			r.cpuSum += *t.CPU
			r.cpuN++
		}
		r.mem, r.seen = t.Memory, now
		if now.Sub(r.open) >= HistoryEvery-time.Second {
			r.close(now)
		}
	}
	for id, r := range h.rings {
		if now.Sub(r.seen) > HistoryEvery*HistoryKeep {
			delete(h.rings, id)
		}
	}
}

func (r *histRing) close(now time.Time) {
	p := LoadPoint{At: now.UTC(), Memory: r.mem}
	if r.cpuN > 0 {
		c := round2(r.cpuSum / float64(r.cpuN))
		p.CPU = &c
	}
	r.points = append(r.points, p)
	if n := len(r.points); n > HistoryKeep {
		r.points = append(r.points[:0:0], r.points[n-HistoryKeep:]...)
	}
	r.open, r.cpuSum, r.cpuN = now, 0, 0
}

// of is a copy of id's points, oldest first; nil for a thread it has not read.
func (h *loadHistory) of(id string) []LoadPoint {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rings[id]
	if r == nil {
		return nil
	}
	return append([]LoadPoint(nil), r.points...)
}
