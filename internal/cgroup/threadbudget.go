package cgroup

// Decision 0032 slice 3 as V0.thread-share enforces it: each thread's cgroup
// (its scope, or agents/<thread> in the unit layout) has a memory.high of its
// own, a share of the agents' budget that floats with how many threads are
// active, so one thread's undeclared work slows itself before it fills the
// budget every thread shares.
//
//   - The share is the budget over the active threads, never below
//     shareFloorPercent of it. A thread is active when its working memory is
//     over activePercent of the budget or it holds a slot.
//   - A slot holder's admitted job has its own memory.high in job/
//     (V0.job-limits): the thread's limit is the share plus that limit, and no
//     limit while the job has none.
//   - memory.high with no swap room is a livelock (decision 0032), and a
//     thread that grows on while the agents' swap is full fills the slice
//     until the kernel's OOM kills across every thread's scope (V0.thread-share:
//     64 processes of several threads at once). So while the agents' swap is
//     full a thread over its share trades its memory.high for a memory.max
//     where it stands (its memory plus capMarginPercent of the budget): it
//     runs on unthrottled, and if it grows the OOM is its own. The cap goes
//     when the swap is below swapCapClear of its limit.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// shareFloorPercent is the least share of the agents' budget a thread's
	// memory.high is set to.
	shareFloorPercent = 25
	// activePercent is the working memory, as a share of the budget, at which
	// a thread counts as active and divides the share.
	activePercent = 2
	// capMarginPercent is what a capped thread may still grow, as a share of
	// the budget, before its memory.max.
	capMarginPercent = 3
	// swapCapClear is the share of agents/memory.swap.max below which the
	// caps go (they come at SwapFullShare).
	swapCapClear = 0.8
	// budgetLogEvery is how often a thread over the share is logged, and the summary.
	budgetLogEvery = time.Minute
)

// budgetSeen is what the budget remembers of a thread, under Tree.mu. The
// counters are from the start of the time the next over line will cover.
type budgetSeen struct {
	logged, since  time.Time
	events, faults uint64
	high           string // the memory.high last written ("" none yet)
	capped         uint64 // the memory.max while capped, 0 for none
	// cg is the cgroup all this is about (V0.budget-ended-scope): a thread's
	// next scope has no limit yet, whatever its last one had.
	cg os.FileInfo
	// The last error of each write, "" when it took.
	capFailed, highFailed string
}

// budgetFailed logs a write that did not take, once until one takes or the
// error is another: the write itself is tried again at each tick.
func (t *Tree) budgetFailed(last *string, what, thread string, err error) {
	if msg := err.Error(); msg != *last {
		*last = msg
		t.Logf("guard: budget could not %s thread=%s: %v", what, thread, err)
	}
}

func (t *Tree) budgetClock() time.Time {
	if t.budgetNow != nil {
		return t.budgetNow()
	}
	return time.Now()
}

func inMB(n uint64) string { return fmt.Sprintf("%dMB", n>>20) }

// threadReading is one thread's memory at a tick.
type threadReading struct {
	name, dir        string
	current, working uint64
	held             bool
	cg               os.FileInfo
}

// noProcess reports a cgroup the kernel says holds no process, its children
// included.
func noProcess(dir string) bool {
	n, ok := ReadKey(filepath.Join(dir, "cgroup.events"), "populated")
	return ok && n == 0
}

// ThreadShare returns the share each thread gets of budget with active
// threads active: budget / active, never below the floor, 0 (no limit) when
// it would be the whole budget.
func ThreadShare(budget uint64, active int) uint64 {
	if budget == 0 {
		return 0
	}
	share := budget * shareFloorPercent / 100
	if active > 0 {
		share = max(share, budget/uint64(active))
	}
	if share >= budget {
		return 0
	}
	return share
}

// threadHigh is the thread's memory.high for share and the memory.high of its
// slot's job (jobHigh, "" when it holds none), and why.
func threadHigh(share uint64, held bool, jobHigh string, budget, page uint64) (string, string) {
	if share == 0 {
		return "max", "whole-budget"
	}
	v, why := share, "share"
	if held {
		j, err := strconv.ParseUint(jobHigh, 10, 64)
		if err != nil {
			return "max", "slot-no-job-limit"
		}
		v, why = v+j, "slot"
	}
	if v >= budget {
		return "max", "slot-fills-budget"
	}
	return strconv.FormatUint(max(v/page*page, page), 10), why
}

// ApplyThreadBudget writes each thread's memory.high (and, while the agents'
// swap is full, the memory.max of a thread over its share) and logs who is
// over. held are the threads holding a slot, by thread ID.
func (t *Tree) ApplyThreadBudget(held map[string]bool) {
	if t == nil {
		return
	}
	now := t.budgetClock()
	agents := t.agentsDir()
	budget := t.memoryBudget()
	swapUsed, swapLimit := ReadBytes(filepath.Join(agents, "memory.swap.current")), ReadBytes(filepath.Join(agents, "memory.swap.max"))
	swapFull := swapLimit > 0 && float64(swapUsed) >= SwapFullShare*float64(swapLimit)
	swapClear := swapLimit == 0 || float64(swapUsed) < swapCapClear*float64(swapLimit)
	page := uint64(os.Getpagesize())

	byName := make(map[string]bool, len(held))
	for id := range held {
		byName[UnsafeChars.ReplaceAllString(id, "_")] = true
	}
	var rs []threadReading
	live := map[string]bool{}
	active := 0
	for _, c := range t.ThreadCgroups() {
		// A thread with two cgroups (a handover, or one from before the
		// switch to scopes) is limited where its newest process runs.
		if c.Name == DeployDir || live[c.Name] || c.Dir != t.ThreadDir(c.Name) {
			continue
		}
		// V0.budget-ended-scope: a scope that ended holds nothing to limit, and
		// systemd may not know its unit any more. A slot its thread holds
		// counts all the same: the next scope is on its way.
		live[c.Name] = true
		cg, err := os.Stat(c.Dir)
		if err != nil || noProcess(c.Dir) {
			if byName[c.Name] {
				active++
			}
			continue
		}
		r := threadReading{cg: cg, name: c.Name, dir: c.Dir, held: byName[c.Name], current: ReadBytes(filepath.Join(c.Dir, "memory.current"))}
		r.working = r.current
		if in, ok := ReadKey(filepath.Join(c.Dir, "memory.stat"), "inactive_file"); ok && in <= r.current {
			r.working -= in
		}
		if r.held || (budget > 0 && r.working > budget*activePercent/100) {
			active++
		}
		rs = append(rs, r)
	}
	share := ThreadShare(budget, active)

	t.mu.Lock()
	if t.budgetSeen == nil {
		t.budgetSeen = map[string]budgetSeen{}
	}
	for name := range t.budgetSeen {
		if !live[name] {
			delete(t.budgetSeen, name)
		}
	}
	t.mu.Unlock()

	over, limited, capped := 0, 0, 0
	for _, r := range rs {
		jobHigh := ""
		if r.held {
			b, _ := os.ReadFile(filepath.Join(r.dir, JobDir, "memory.high"))
			jobHigh = strings.TrimSpace(string(b))
		}
		high, why := threadHigh(share, r.held, jobHigh, budget, page)
		ref, _ := strconv.ParseUint(high, 10, 64)
		isOver := ref > 0 && r.working > ref

		t.mu.Lock()
		s, known := t.budgetSeen[r.name]
		t.mu.Unlock()
		if !known || !os.SameFile(s.cg, r.cg) {
			s = budgetSeen{cg: r.cg}
			// What the cgroup holds now: a limit or a cap from before a
			// restart of fyrd is taken over, not written again.
			s.high = ReadValue(filepath.Join(r.dir, "memory.high"))
			if v, err := strconv.ParseUint(ReadValue(filepath.Join(r.dir, "memory.max")), 10, 64); err == nil {
				s.capped = v
			}
		}
		capTo := s.capped
		switch {
		case capTo == 0 && swapFull && isOver:
			capTo = r.current + budget*capMarginPercent/100
			capTo = max(capTo/page*page, page)
		case capTo != 0 && (swapClear || ref == 0):
			capTo = 0
		}
		if capTo != s.capped {
			want, verb := "max", "uncapped"
			if capTo != 0 {
				want, verb = strconv.FormatUint(capTo, 10), "capped"
			}
			if err := t.setAttr(r.dir, "memory.max", want); err != nil {
				t.budgetFailed(&s.capFailed, "cap", r.name, err)
				capTo = s.capped
			} else {
				s.capFailed = ""
				t.Logf("guard: budget %s thread=%s max=%s working=%s mem=%s agents_swap=%s/%s", verb, r.name, want, inMB(r.working), inMB(r.current), inMB(swapUsed), inMB(swapLimit))
			}
		}
		// The cap is in place before memory.high lifts, and only if it took.
		if capTo != 0 {
			high, why = "max", "swap-full-cap"
		}
		if high != s.high {
			if err := t.setAttr(r.dir, "memory.high", high); err != nil {
				t.budgetFailed(&s.highFailed, "limit", r.name, err)
			} else {
				s.highFailed = ""
				was := s.high
				if was == "" {
					was = "none"
				}
				t.Logf("guard: budget limit thread=%s high=%s was=%s why=%s share=%s active=%d working=%s", r.name, highMB(high), highMB(was), why, inMB(share), active, inMB(r.working))
				s.high = high
			}
		}
		s.capped = capTo
		if high != "max" {
			limited++
		}
		if capTo != 0 {
			capped++
		}
		if t.observeThread(now, r, ref, why, &s) {
			over++
		}
		t.mu.Lock()
		t.budgetSeen[r.name] = s
		t.mu.Unlock()
	}

	t.mu.Lock()
	summary := (over > 0 || capped > 0) && now.Sub(t.budgetSummary) >= budgetLogEvery
	if summary {
		t.budgetSummary = now
	}
	t.mu.Unlock()
	if summary {
		t.Logf("guard: budget summary share=%s budget=%s threads=%d active=%d limited=%d over=%d capped=%d agents_mem=%s agents_swap=%s/%s",
			inMB(share), inMB(budget), len(rs), active, limited, over, capped, inMB(ReadBytes(filepath.Join(agents, "memory.current"))), inMB(swapUsed), inMB(swapLimit))
	}
}

// memoryBudget is the agents' memory budget every bound is sized from:
// agents/memory.high, else memory.max, else MemoryShare of the RAM, as the
// guard's capacity counts it (V0.no-budget-bounds). A budget of 0 turned the
// share, the cap while the swap is full and the job limits off, so a slice
// whose limits were lifted at runtime ran into the host's global OOM.
func (t *Tree) memoryBudget() uint64 {
	proc := t.proc
	if proc == "" {
		proc = "/proc"
	}
	return Capacity(t, proc, 1, MemoryShare).Memory
}

// ReadValue is a control file's value, "max" when it is missing.
func ReadValue(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "max"
	}
	return strings.TrimSpace(string(b))
}

// highMB is a memory.high value for the log: "max", "none", or in MB.
func highMB(v string) string {
	if n, err := strconv.ParseUint(v, 10, 64); err == nil {
		return inMB(n)
	}
	return v
}

// observeThread logs, at most once per budgetLogEvery, that the thread's
// working memory is over ref (0 for no limit), and reports whether it is. s is
// the thread's entry, updated in place.
func (t *Tree) observeThread(now time.Time, r threadReading, ref uint64, why string, s *budgetSeen) bool {
	d := r.dir
	events, _ := ReadKey(filepath.Join(d, "memory.events"), "high")
	faults, _ := ReadKey(filepath.Join(d, "memory.stat"), "pgmajfault")
	isOver := ref > 0 && r.working > ref

	if s.since.IsZero() {
		s.since, s.events, s.faults = now, events, faults
	}
	logIt := isOver && now.Sub(s.logged) >= budgetLogEvery
	prev := *s
	switch {
	case logIt:
		s.logged, s.since, s.events, s.faults = now, now, events, faults
	case !isOver:
		s.since, s.events, s.faults = now, events, faults
	}

	if logIt {
		rate := uint64(0)
		if secs := now.Sub(prev.since).Seconds(); secs >= 1 && faults >= prev.faults {
			rate = uint64(float64(faults-prev.faults) * float64(os.Getpagesize()) / secs)
		}
		p, _ := ReadPSI(filepath.Join(d, "memory.pressure"))
		t.Logf("guard: budget over thread=%s why=%s working=%s mem=%s limit=%s swap=%s read_back=%s/s high_events=+%d psi_some=%.0f psi_full=%.0f",
			r.name, why, inMB(r.working), inMB(r.current), inMB(ref), inMB(ReadBytes(filepath.Join(d, "memory.swap.current"))), inMB(rate), events-min(events, prev.events), p.Some, p.Full)
	}
	return isOver
}
