package jobs

// V0.short-class: a foreground command is measured from its own start (the
// gate let it run) to its own end (its tool call ended), not from its thread's
// hold. The hold starts and ends at a tick, waits for the sweep and covers
// every command in it, so `chmod +x` had learned walls of 144 s and a status
// script a peak of 2 GB.

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
)

// ownSpan is the least time a run's CPU is spread over. A 0.2 s command that
// used one core for all of it costs the host 0.04 cores of a reading, as the
// sampler (ProbeEvery) would have seen it, not one core.
const ownSpan = 5 * time.Second

// idleHold is how long the pool keeps a hold whose work is over
// (guard.SlotIdle; TestIdleHoldIsTheSweeps holds the two together).
const idleHold = 2 * time.Minute

// ownRun is a running command's reading at its start.
type ownRun struct {
	at     time.Time
	r      cgroup.Reading
	peak   *os.File // memory.peak reset at the start; nil without it
	shared bool     // another heavy command of the thread ran beside it
	done   bool     // it ended and taught its class
}

func (o *ownRun) close() {
	if o != nil && o.peak != nil {
		o.peak.Close()
		o.peak = nil
	}
}

func closeOwn(l []jobCall) {
	for _, c := range l {
		c.own.close()
	}
}

// MeterTree is a Jobs.Meter that reads the threads' cgroups in t.
func MeterTree(t *cgroup.Tree) func(string, bool) (cgroup.Reading, *os.File, bool) {
	if t == nil {
		return nil
	}
	return func(thread string, peak bool) (cgroup.Reading, *os.File, bool) {
		dir := t.ThreadDir(cgroup.UnsafeChars.ReplaceAllString(thread, "_"))
		r := cgroup.ReadCgroup(dir)
		if !r.HasCPU {
			return r, nil, false
		}
		var f *os.File
		if peak {
			f = cgroup.OpenPeak(dir)
		}
		return r, f, true
	}
}

// callLocked is thread's call toolUse that has not ended, nil without one.
// Call it with j.mu held.
func (j *Jobs) callLocked(thread, toolUse string) *jobCall {
	find := func(l []jobCall) *jobCall {
		for i := len(l) - 1; i >= 0; i-- {
			if l[i].id == toolUse && l[i].end.IsZero() {
				return &l[i]
			}
		}
		return nil
	}
	if h := j.holds[thread]; h != nil {
		if c := find(h.calls); c != nil {
			return c
		}
	}
	return find(j.pending[thread])
}

// CallStarted says the gate let thread's tool call toolUse run now: its own
// measures start here, after any wait at the gate.
func (j *Jobs) CallStarted(thread, toolUse string) {
	if j == nil || toolUse == "" || j.Meter == nil {
		return
	}
	j.mu.Lock()
	known := j.callLocked(thread, toolUse) != nil
	j.mu.Unlock()
	if !known { // not a heavy command
		return
	}
	r, f, ok := j.Meter(thread, true)
	if !ok {
		return
	}
	o := &ownRun{at: j.now(), r: r, peak: f}
	j.mu.Lock()
	defer j.mu.Unlock()
	c := j.callLocked(thread, toolUse)
	if c == nil || c.own != nil {
		o.close()
		return
	}
	beside := func(l []jobCall) {
		for i := range l {
			x := &l[i]
			// A command with no tool call is a late admission: it runs.
			if x == c || !x.live() || (x.own == nil && x.id != "") {
				continue
			}
			o.shared = true
			if x.own != nil {
				x.own.shared = true
			}
		}
	}
	if h := j.holds[thread]; h != nil {
		beside(h.calls)
	}
	beside(j.pending[thread])
	c.own, c.at = o, o.at
}

// ownEnd is the run of thread's foreground call toolUse, which ends now; none
// when it was not measured (never started, background, no meter).
func (j *Jobs) ownEnd(thread, toolUse string) []measured {
	if j.Meter == nil {
		return nil
	}
	j.mu.Lock()
	c := j.callLocked(thread, toolUse)
	if c == nil || c.own == nil || c.bg || c.own.done {
		j.mu.Unlock()
		return nil
	}
	o, class := c.own, c.class
	o.done = true // this call ends it; a hold that ends meanwhile teaches nothing
	peakFd := o.peak
	o.peak = nil
	shared, maxMem, kind := o.shared, uint64(0), resource.Test
	if h := j.holds[thread]; h != nil {
		kind = h.kind
	}
	j.mu.Unlock()
	if peakFd != nil {
		defer peakFd.Close()
		maxMem = peakOf(peakFd)
	}
	r, _, ok := j.Meter(thread, false)
	now := j.now()
	wall := now.Sub(o.at)
	if !ok || wall <= 0 || r.CPU < o.r.CPU {
		return nil
	}
	cs := float64(r.CPU-o.r.CPU) / 1e6
	cores := cs / max(wall, ownSpan).Seconds()
	demand := cores
	if o.r.HasStall && r.HasStall && r.Stall >= o.r.Stall {
		stalled := float64(r.Stall-o.r.Stall) / 1e6 / wall.Seconds()
		demand = cores / max(1-clamp01(stalled), 1/demandMax)
	}
	m := measured{own: !shared, shared: shared, JobRecord: JobRecord{
		Class: class, Thread: thread, Kind: kind, Start: o.at.UTC(), End: now.UTC(),
		Wall: round2(wall.Seconds()), CoreSeconds: round2(cs), Cores: round2(cores), Demand: round2(demand),
	}}
	if m.Wall == 0 {
		m.Wall = 0.01
	}
	if maxMem = max(maxMem, r.Mem); maxMem > o.r.Mem {
		m.Peak = maxMem - o.r.Mem
	}
	if j.Project != nil {
		if p := j.Project(thread); p != "" {
			m.Project, m.Class = p, p+": "+class
		}
	}
	return []measured{m}
}

// peakOf reads a memory.peak fd; 0 when it cannot.
func peakOf(f *os.File) uint64 {
	buf := make([]byte, 32)
	n, _ := f.ReadAt(buf, 0)
	v, err := strconv.ParseUint(strings.TrimSpace(string(buf[:n])), 10, 64)
	if err != nil {
		return 0
	}
	return v
}
