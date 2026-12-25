package jobs

// a foreground command is measured from its own start (the
// gate let it run) to its own end (its tool call ended), not from its thread's
// hold. The hold starts and ends at a tick, waits for the sweep and covers
// every command in it, so `chmod +x` had learned walls of 144 s and a status
// script a peak of 2 GB.

import (
	"os"
	"path/filepath"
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
	peak   *peakMeter // the memory since the start
	shared bool       // another heavy command of the thread ran beside it
	done   bool       // it ended and taught its class
	work   uint64     // the highest working set read while it ran
	mem    uint64     // the highest memory, page cache included, read then
	reads  int        // and how many readings that is
}

// worked is how much the working set grew at its highest over a run whose
// memory, page cache included, grew by peak. The kernel keeps no peak without
// the cache, so it is the highest one read, plus what the peak rose above the
// highest reading: a spike between two readings counts as real. A run too
// short for two readings has only its peak to say.
func (o *ownRun) worked(peak uint64) uint64 {
	if o.reads < 2 {
		return peak
	}
	over := func(v, base uint64) uint64 { return max(v, base) - base }
	seen := over(o.mem, o.r.Mem)
	return min(peak, over(o.work, o.r.Working())+over(peak, seen))
}

func (o *ownRun) close() {
	if o != nil && o.peak != nil {
		o.peak.close()
		o.peak = nil
	}
}

// peakMeter reads how much a thread's memory grew at its highest since the
// meter was made. a thread's scope is systemd's, so its
// memory.peak cannot be reset, and a run learned only what it still held at
// its end. The leaves are Fyr's: the command starts in cli/ and is moved to
// job/, so its peak is at most the two leaves' together. Another command's
// reset forgets an earlier peak (the kernel keeps one for all readers); the
// two ran side by side then, and the run counts as shared.
type peakMeter struct {
	grew  func() uint64
	close func()
}

// leafPeak is a peakMeter over the thread cgroup dir; nil where cli/'s peak
// cannot be reset.
func leafPeak(dir string) *peakMeter {
	leaf := func(name string) (*os.File, uint64) {
		d := filepath.Join(dir, name)
		f := cgroup.OpenPeak(d)
		return f, cgroup.ReadBytes(filepath.Join(d, "memory.current"))
	}
	cli, cli0 := leaf(cgroup.CLIDir)
	if cli == nil {
		return nil
	}
	job, job0 := leaf(cgroup.JobDir)
	over := func(peak, base uint64) uint64 { return max(peak, base) - base }
	return &peakMeter{
		grew: func() uint64 {
			g := over(peakOf(cli), cli0)
			if job != nil {
				return g + over(peakOf(job), job0)
			}
			// job/ was made for this run: its peak is all the run's.
			return g + cgroup.ReadBytes(filepath.Join(dir, cgroup.JobDir, "memory.peak"))
		},
		close: func() {
			cli.Close()
			if job != nil {
				job.Close()
			}
		},
	}
}

func closeOwn(l []jobCall) {
	for _, c := range l {
		c.own.close()
	}
}

// MeterTree is a Jobs.Meter that reads the threads' cgroups in t.
func MeterTree(t *cgroup.Tree) func(string, bool) (cgroup.Reading, *peakMeter, bool) {
	if t == nil {
		return nil
	}
	return func(thread string, peak bool) (cgroup.Reading, *peakMeter, bool) {
		dir := t.ThreadDir(cgroup.UnsafeChars.ReplaceAllString(thread, "_"))
		r := cgroup.ReadCgroup(dir)
		if !r.HasCPU {
			return r, nil, false
		}
		if peak {
			return r, leafPeak(dir), true
		}
		return r, nil, true
	}
}

// carryLocked takes out of h, whose hold ended, the calls that go on, for the
// thread's next hold: those that still wait at the gate, and
// with replaced (a grow's grant made a new hold) the measured one that runs.
// They were lost with the hold, so a queued command was never measured. Call
// it with j.mu held.
func (j *Jobs) carryLocked(owner string, h *hold, replaced bool) {
	var keep []jobCall
	for _, c := range h.calls {
		h.waited = h.waited || c.waits
		runs := replaced && !c.bg && c.own != nil
		if !c.end.IsZero() || (!c.waits && !runs) {
			keep = append(keep, c)
			continue
		}
		h.carried = h.carried || runs
		if j.pending == nil {
			j.pending = map[string][]jobCall{}
		}
		j.pending[owner] = j.keepLast(append(j.pending[owner], c))
	}
	h.calls = keep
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
	c := j.callLocked(thread, toolUse)
	if c == nil { // not a heavy command
		j.mu.Unlock()
		return
	}
	c.waits = false
	j.mu.Unlock()
	r, f, ok := j.Meter(thread, true)
	if !ok {
		return
	}
	o := &ownRun{at: j.now(), r: r, peak: f}
	j.mu.Lock()
	defer j.mu.Unlock()
	c = j.callLocked(thread, toolUse)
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
	peak := o.peak
	o.peak = nil
	shared, kind := o.shared, resource.Test
	if h := j.holds[thread]; h != nil {
		kind = h.kind
	}
	j.mu.Unlock()
	grew := uint64(0)
	if peak != nil {
		grew = peak.grew()
		peak.close()
	}
	r, _, ok := j.Meter(thread, false)
	now := j.now()
	wall := now.Sub(o.at)
	if !ok || wall <= 0 || r.CPU < o.r.CPU {
		return nil
	}
	cs := float64(r.CPU-o.r.CPU) / 1e6
	run := ran(max(wall, ownSpan).Seconds(), frozenSince(o.r.Frozen, r.Frozen))
	cores := cs / run
	demand := cores
	if o.r.HasStall && r.HasStall && r.Stall >= o.r.Stall {
		stalled := float64(r.Stall-o.r.Stall) / 1e6 / run
		demand = cores / max(1-clamp01(stalled), 1/demandMax)
	}
	// Without a peak the memory at the end is a floor, which no class may take
	// as its own: the run then teaches as a hold does.
	m := measured{own: !shared && peak != nil, shared: shared, JobRecord: JobRecord{
		Class: class, Thread: thread, Kind: kind, Start: o.at.UTC(), End: now.UTC(),
		Wall: round2(wall.Seconds()), CoreSeconds: round2(cs), Cores: round2(cores), Demand: round2(demand),
	}}
	if m.Wall == 0 {
		m.Wall = 0.01
	}
	m.Peak = max(grew, max(r.Mem, o.r.Mem)-o.r.Mem)
	m.Work = min(m.Peak, o.worked(m.Peak))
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
