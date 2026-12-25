package slots

import (
	"cmp"
	"slices"
	"time"
)

// The queue's order (V0.queue-fast-fair). With Pool.Wall the pool sorts its
// waiters before it asks for the head, and every sort takes the time each has
// waited anew:
//
//  1. Fyr's own priority waits.
//  2. The waiters the owner put in order (Reorder, Run now), in that order. A
//     job of a higher project priority than all of them that came later still
//     goes ahead.
//  3. The project's priority. A waiter that has waited RankAfter counts one
//     step higher, so normal is never starved by high nor low by normal; low
//     never reaches high.
//  4. The waiters that have waited RankAfter, the oldest first: no job waits
//     behind newer ones for longer than that.
//  5. The response ratio, (waited + typical run) / typical run, highest first:
//     a 20 s check goes ahead of a 10 min suite that came a minute earlier,
//     and the suite gains on every newer check as it waits. It is divided by
//     one more than the jobs its project runs now, so a project with one
//     thread is not last behind a project with ten.

// The typical run counts within these bounds: below, a few seconds more or
// less say nothing; above, a very long job is not put off for its length.
const (
	wallMin = 15 * time.Second
	wallMax = 10 * time.Minute
)

type orderKey struct {
	block   int // 0 priority, 1 later and higher than the pinned, 2 pinned, 3 the rest
	pin     int
	rank    int
	overdue bool
	since   time.Time
	ratio   float64
}

func (k orderKey) compare(o orderKey) int {
	if c := cmp.Compare(k.block, o.block); c != 0 || k.block == 0 {
		return c
	}
	if k.block == 2 {
		return cmp.Compare(k.pin, o.pin)
	}
	if c := cmp.Compare(o.rank, k.rank); c != 0 {
		return c
	}
	if k.overdue != o.overdue {
		if k.overdue {
			return -1
		}
		return 1
	}
	if !k.overdue {
		if c := cmp.Compare(o.ratio, k.ratio); c != 0 {
			return c
		}
	}
	return k.since.Compare(o.since)
}

// sortLocked puts the queue in order; nothing without Wall. Call it with p.mu
// held.
func (p *Pool) sortLocked() {
	if p.Wall == nil || len(p.wait) < 2 {
		return
	}
	now := p.now()
	rank := func(owner string) int {
		if p.Rank == nil {
			return 0
		}
		return p.Rank(owner)
	}
	pinRank, pinned := -1, false
	for _, w := range p.wait {
		if w.Pin > 0 {
			pinRank, pinned = max(pinRank, rank(w.Owner)), true
		}
	}
	var pinAt int64
	for _, w := range p.wait {
		pinAt = max(pinAt, w.PinAt)
	}
	type keyed struct {
		waiter
		k orderKey
	}
	ks := make([]keyed, len(p.wait))
	for i, w := range p.wait {
		waited := max(0, now.Sub(w.Since))
		r := rank(w.Owner)
		k := orderKey{block: 3, pin: w.Pin, rank: r, since: w.Since, overdue: waited >= RankAfter}
		switch {
		case w.Priority:
			k.block = 0
		case w.Pin > 0:
			k.block = 2
		case pinned && r > pinRank && w.Since.UnixNano() > pinAt:
			k.block = 1
		}
		if k.overdue && r < 1 {
			k.rank++
		}
		if k.block == 1 || k.block == 3 {
			wall := min(wallMax, max(wallMin, p.Wall(w.Holder)))
			k.ratio = float64(waited+wall) / float64(wall) / float64(1+p.groupHeldLocked(w.Owner))
		}
		ks[i] = keyed{w, k}
	}
	slices.SortStableFunc(ks, func(a, b keyed) int { return a.k.compare(b.k) })
	for i := range ks {
		p.wait[i] = ks[i].waiter
	}
}

// groupHeldLocked is how many jobs other threads of owner's project run now.
// Call it with p.mu held.
func (p *Pool) groupHeldLocked(owner string) int {
	if p.Group == nil {
		return 0
	}
	mine := p.Group(owner)
	if mine == "" {
		return 0
	}
	n := 0
	for _, h := range p.held {
		if h.Owner != owner && p.Group(h.Owner) == mine {
			n++
		}
	}
	return n
}
