package guard

import (
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.guard-priority: the memory guard follows the project priority
// (V0.project-priority), as the queue, the gate's release and the CPU weights
// already do. Work of a lower project rank is frozen, and ended before oomd,
// before work of a higher one; the one heavy work that always runs is the
// oldest of the highest rank present, not simply the oldest; and a freeze of
// a higher rank wakes first. Within one rank the rules are as before.

// keeper is the heavy work that always runs (V0.guard-wake E4, Buck2's
// "forward progress"): of since's threads, the oldest of the highest project
// rank; "" when since is empty. Equal times go to the smaller id, so the
// answer does not depend on the map's order.
func keeper(since map[string]time.Time, rank func(string) int) string {
	best := ""
	for th, at := range since {
		if best == "" {
			best = th
			continue
		}
		r, br := rank(th), rank(best)
		switch {
		case r != br:
			if r > br {
				best = th
			}
		case at.Before(since[best]) || (at.Equal(since[best]) && th < best):
			best = th
		}
	}
	return best
}

// holdKeeper is keeper over the holds that run, in their order: the first
// of equals, as the oldest hold was.
func holdKeeper(held []resource.Holder, rank func(string) int) string {
	var best *resource.Holder
	for i := range held {
		h := &held[i]
		if best == nil {
			best = h
			continue
		}
		if r, br := rank(h.Owner), rank(best.Owner); r > br || (r == br && h.Since.Before(best.Since)) {
			best = h
		}
	}
	if best == nil {
		return ""
	}
	return best.Owner
}

// rank is thread's project priority: 1 high, 0 normal, -1 low.
func (t *tick) rank(thread string) int { return t.in.View.Rank(thread) }

// maxRank is above every project rank: no rank is left out.
const maxRank = 1 << 30
