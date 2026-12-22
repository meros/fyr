package hostload

// V0.guard-own-limits: a stall that a cgroup in the agents' tree makes at
// its own memory.high is not the host's memory running short.
//
// Fyr sets a memory.high on each job (V0.job-limits) and on each thread
// (the thread budget). A cgroup that hits it reclaims its own pages and
// stalls, and the agents' slice reads that stall as its own: the slice's
// full stall is the time when every task in it waits for memory, and with
// one busy job (the others idle on the network) that is the job's stall. On
// 21 Dec 262 of 264 "memory short" episodes had no reason but the agents'
// critical stall (the host's stall ok in 254, headroom 40 % or more in 262).
// They held the gate, froze 140 jobs and shrank the budget.
//
// The reader walks the agents' tree. A cgroup is held at its own limit when
// its memory.high is set and its own memory.events.local "high" rose within
// OwnLimitWindow. The agents' stall is then read from the other cgroups: those
// that are not held and hold none that is. A real shortage stalls them too, or
// fills the slice to its own memory.high (then nothing is discounted), or
// shows in the host's stall, the headroom or the unit's stall near oomd's
// limit, which this does not touch. Nor does it hold under OwnLimitRoom of
// headroom: there the limits share out a budget that is short.

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cgroup"
)

// OwnLimitWindow is how long after its last memory.high event a cgroup
// counts as held at its own limit: avg10 decays over tens of seconds after
// the reclaim stops.
const OwnLimitWindow = 30 * time.Second

// OwnLimitRoom is the least headroom (share of the agents' memory) at which
// a stall at the cgroups' own limits is left out: room their limits can
// lift into. Below it the limits share out a budget that is running short
// (two 7 GB jobs in 12 GB, each held at its part, keep the slice under its
// memory.high), and the stall is the shortage. On 21 Dec 262 of the 264
// episodes had 40 % or more.
const OwnLimitRoom = 0.25

// ownLimitDepth is how deep the walk goes under the agents' cgroup: the
// thread (agents/<t> or its scope), then job/, undeclared/, cli/, then
// job/<n>.
const ownLimitDepth = 3

// limitSeen is what the reader saw of one cgroup at its last read.
type limitSeen struct {
	events uint64    // memory.events.local high
	rose   time.Time // when it last rose; zero for never
	total  uint64    // memory.pressure full total (µs)
	at     time.Time
}

// OwnLimits is the agents' stall read apart from Fyr's own limits: what the
// slice read (Full, avg10 percent), the cgroups held at their own
// memory.high (relative to the agents' cgroup) and the stall of the others
// (Others, the most of avg10 and the rate since the last read, percent).
type OwnLimits struct {
	Full   float64  `json:"full"`
	Others float64  `json:"others"`
	Held   []string `json:"held"`
}

// ownLimits reads the agents' tree under s.mu. It returns nil when no
// cgroup is held at its own limit, or the agents' cgroup itself is (its
// memory.high is the agents' budget: a real shortage).
func (s *Sampler) ownLimits(agents string, full float64) *OwnLimits {
	now := s.now()
	seen := make(map[string]limitSeen, len(s.limits))
	held := func(dir string) bool {
		high := cgroup.ReadValue(filepath.Join(dir, "memory.high"))
		ev, ok := cgroup.ReadKey(filepath.Join(dir, "memory.events.local"), "high")
		if !ok {
			ev, ok = cgroup.ReadKey(filepath.Join(dir, "memory.events"), "high")
		}
		prev, had := s.limits[dir]
		cur := prev
		cur.events = ev
		switch {
		case !ok:
		case had && ev > prev.events:
			cur.rose = now
		case !had && ev > 0 && high != "" && high != "max":
			// First sight (a new cgroup, or fyrd started): it hit its
			// limit at some point; count it only while it sits at it.
			if h, cur0 := cgroup.ReadBytes(filepath.Join(dir, "memory.high")), cgroup.ReadBytes(filepath.Join(dir, "memory.current")); h > 0 && cur0 >= h-h/10 {
				cur.rose = now
			}
		}
		seen[dir] = cur
		return high != "" && high != "max" && !cur.rose.IsZero() && now.Sub(cur.rose) < OwnLimitWindow
	}
	stall := func(dir string) float64 {
		p, ok := cgroup.ReadPSI(filepath.Join(dir, "memory.pressure"))
		if !ok || !p.HasFull {
			return 0
		}
		v := p.Full
		c := seen[dir]
		prev, had := s.limits[dir]
		if had && !prev.at.IsZero() && p.FullTotal >= prev.total {
			if gap := now.Sub(prev.at); gap > 0 && gap <= time.Minute {
				v = max(v, float64(p.FullTotal-prev.total)/float64(gap.Microseconds())*100)
			}
		}
		c.total, c.at = p.FullTotal, now
		seen[dir] = c
		return v
	}
	out := &OwnLimits{Full: full}
	// walk says whether dir is held or holds a cgroup that is; a cgroup
	// that is neither counts with its whole subtree in Others.
	var walk func(dir, rel string, depth int) bool
	walk = func(dir, rel string, depth int) bool {
		if held(dir) {
			out.Held = append(out.Held, rel)
			return true
		}
		var kids []string
		if depth < ownLimitDepth {
			es, _ := os.ReadDir(dir)
			for _, e := range es {
				if e.IsDir() {
					kids = append(kids, e.Name())
				}
			}
		}
		any := false
		var clear []string
		for _, k := range kids {
			if walk(filepath.Join(dir, k), filepath.Join(rel, k), depth+1) {
				any = true
			} else {
				clear = append(clear, k)
			}
		}
		if !any {
			return false
		}
		for _, k := range clear {
			out.Others = max(out.Others, stall(filepath.Join(dir, k)))
		}
		return true
	}
	sliceHeld := held(agents)
	es, _ := os.ReadDir(agents)
	var clear []string
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		if !walk(filepath.Join(agents, e.Name()), e.Name(), 1) {
			clear = append(clear, e.Name())
		}
	}
	if len(out.Held) > 0 {
		for _, k := range clear {
			out.Others = max(out.Others, stall(filepath.Join(agents, k)))
		}
	}
	s.limits = seen
	if sliceHeld || len(out.Held) == 0 {
		return nil
	}
	sort.Strings(out.Held)
	out.Others = round2(out.Others)
	return out
}

// HeldNames is the held cgroups for a log line: each thread's id and the
// part of it held ("t_b343…/job"), at most three and "+N".
func (o *OwnLimits) HeldNames() string {
	if o == nil {
		return ""
	}
	names := make([]string, 0, len(o.Held))
	for _, h := range o.Held {
		parts := strings.Split(h, string(filepath.Separator))
		if n, _, ok := cgroup.ScopeThread(parts[0]); ok {
			parts[0] = n
		}
		names = append(names, strings.Join(parts, "/"))
	}
	if len(names) > 3 {
		return strings.Join(names[:3], ",") + ",+" + strconv.Itoa(len(names)-3)
	}
	return strings.Join(names, ",")
}
