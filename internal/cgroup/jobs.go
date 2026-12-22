package cgroup

// Decision 0029 section 2 (#185): a record per slot hold, measured from the
// holder's thread cgroup: its class (project + the heavy command the gate
// hook saw, else the slot's kind), core-seconds, mean cores, CPU demand,
// memory peak and wall time. The thread's own baseline (its CLI, just
// before the grant) is taken off. S1 only measures; nothing is admitted by
// these numbers yet.

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/kvstore"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/lockwatch"
)

// jobsKey is where the records are kept in the store's KV table.
const jobsKey = "slot-jobs"

// seenKey is where the threads' newest heavy-command classes are kept in
// the store's KV table (V0.job-class-restart, V0.persist-runtime-state).
const seenKey = "slot-seen"

type savedSeen struct {
	Class string    `json:"class"`
	At    time.Time `json:"at"`
}

// KeepJobs is how many records are kept.
const KeepJobs = 200

// baselineMax caps the cores taken off as the thread's baseline, so a
// thread that was already busy before the grant does not hide its job.
const baselineMax = 0.25

// demandMax caps CPU demand at this many times the CPU the job got.
const demandMax = 4.0

// JobRecord is one finished slot hold.
type JobRecord struct {
	Class   string    `json:"class"`
	Thread  string    `json:"thread"`
	Project string    `json:"project,omitempty"`
	Kind    string    `json:"kind"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	// Wall is the hold's length in seconds.
	Wall        float64 `json:"wall"`
	CoreSeconds float64 `json:"coreSeconds"`
	Cores       float64 `json:"cores"`
	// Demand is Cores over the share of time the job's cgroup was not
	// stalled on CPU: what it would have used, capped at 4×.
	Demand float64 `json:"demand"`
	// Peak is the memory peak above the thread's memory at the grant.
	Peak uint64 `json:"peak"`
	// Slowdown is the host's mean s during the hold; 0 without a probe.
	Slowdown float64 `json:"slowdown,omitempty"`
}

// JobClass sums a class's records for the load: its runs, the newest
// record's measures and the median wall time of its last ten.
type JobClass struct {
	Class  string    `json:"class"`
	Runs   int       `json:"runs"`
	Cores  float64   `json:"cores"`
	Demand float64   `json:"demand"`
	Peak   uint64    `json:"peak"`
	Wall   float64   `json:"wall"`
	At     time.Time `json:"at"`
	// Decision 0029 S3, V0.163: the class's need on this host now as
	// percentages (CPU, memory) and how many runs it is learned from; 0
	// when not learned. Cost is the old one-number form for one release.
	CPUPct  float64 `json:"cpuPct,omitempty"`
	MemPct  float64 `json:"memPct,omitempty"`
	Cost    float64 `json:"cost,omitempty"`
	Learned int     `json:"learned,omitempty"`
}

type hold struct {
	kind              string
	since, last       time.Time
	active            time.Time // #174: the newest heavy command or busy reading
	rate              float64   // decision 0029 S3: cores over the last reading
	rateAt            time.Time
	class             string
	cpu0, stall0      uint64
	cpu, stall        uint64
	mem0, maxMem, mem uint64
	read              bool // cpu0 and mem0 are set
	base              float64
	peak              *os.File
	sSum              float64
	sN                int
	hasStall, hasPeak bool
	// calls: the heavy commands run in the hold (V0.job-class-own-calls),
	// oldest first; owner() names the hold's class from them.
	calls []jobCall
	busy  bool // a reading above its baseline was seen
}

// jobCall is one heavy command a thread ran (V0.job-class-own-calls): its
// class, and when its tool call started and ended. A background or detached
// command, or one with no tool call (a late admission), never ends here: it
// may outlive its call.
type jobCall struct {
	id, class string
	at, end   time.Time
	bg        bool
	own       *ownRun // set once it runs, when it can be measured (V0.short-class)
}

// keepCalls bounds the commands kept per hold or waiting thread.
const keepCalls = 16

// live says c may still run: it has no end (background, untracked or open).
func (c jobCall) live() bool { return c.bg || c.end.IsZero() }

// owner is the class h's measures belong to (V0.job-class-own-calls): the
// oldest command that may still run (a background job that kept the hold,
// the command it was granted for), else the longest finished one. A short
// foreground helper run beside a longer job is never its owner: on host-a a
// 1 s review helper learned 4.3 GB and 380 s walls of a background job in its
// thread, because the newest command named the hold.
func (h *hold) owner() string {
	if c := h.ownerCall(); c != nil {
		return c.class
	}
	return h.class
}

// ownerCall is the command owner names the class of, nil without one.
func (h *hold) ownerCall() *jobCall {
	if len(h.calls) == 0 {
		return nil
	}
	for i := range h.calls {
		if h.calls[i].live() {
			return &h.calls[i]
		}
	}
	best := &h.calls[0]
	for i := range h.calls[1:] {
		if c := &h.calls[i+1]; c.end.Sub(c.at) >= best.end.Sub(best.at) {
			best = c
		}
	}
	return best
}

// Jobs tracks the holds of a pool and keeps their records. Project names a
// thread's project; optional.
type Jobs struct {
	KV      kvstore.Table
	Project func(thread string) string
	// Meter reads a thread now, with a memory.peak fd reset now (nil without
	// one), for a command's own start and end (V0.short-class); nil, or false,
	// where a thread cannot be read at any moment: then the hold's measures
	// teach the class. It is called without j.mu.
	Meter func(thread string, peak bool) (Reading, *os.File, bool)
	// OnLearn hears the unqualified class names whose learned costs just
	// updated, outside j.mu (V0.instant-gate-hold). Optional.
	OnLearn func(classes []string)
	// Now is the clock of Saw; default time.Now.
	Now func() time.Time

	mu     lockwatch.Mutex
	saveMu sync.Mutex // orders the KV writes; taken without mu
	view   atomic.Pointer[JobsView]
	holds  map[string]*hold
	seen   map[string]string    // thread → class of its newest heavy command (in a hold or while waiting)
	seenAt map[string]time.Time // and when
	recs   []JobRecord
	// pending: per thread without a hold, the heavy commands it ran, for the
	// hold its grant makes (V0.job-class-own-calls).
	pending map[string][]jobCall
	costs   learn.Costs // decision 0029 S3: per class (V0.cgroup-learn)
	// projects: the pool's owners' project names, cached by RefreshProjects
	projects map[string]string
	// marks: per thread, the baseline the gate took at its grant
	// (V0.admission-tidy), for the hold the next tick makes.
	marks  map[string]mark
	loaded bool
}

// mark is a thread's reading at its grant, and its memory.peak fd reset then.
type mark struct {
	r    Reading
	peak *os.File
	at   time.Time
}

// markFor is how far a mark may be from its hold's grant and still be its
// baseline: the gate takes it right after the grant.
const markFor = 30 * time.Second

// Mark keeps r, read at the gate's grant at at, as thread's job baseline, and
// peak, its memory.peak fd reset then (nil without one). V0.admission-tidy:
// the hold was made at the first tick after the grant, up to 5 s late, so a
// job's first seconds went into its baseline and a job of a few seconds
// learned about 0 cores.
func (j *Jobs) Mark(thread string, r Reading, peak *os.File, at time.Time) {
	if j == nil {
		if peak != nil {
			peak.Close()
		}
		return
	}
	j.mu.Lock()
	if j.marks == nil {
		j.marks = map[string]mark{}
	}
	old := j.marks[thread]
	j.marks[thread] = mark{r, peak, at.UTC()}
	j.mu.Unlock()
	if old.peak != nil {
		old.peak.Close()
	}
}

func (j *Jobs) load() {
	if j.loaded {
		return
	}
	j.loaded = true
	if j.holds == nil {
		j.holds, j.seen, j.seenAt = map[string]*hold{}, map[string]string{}, map[string]time.Time{}
	}
	j.costs.KV = j.KV // before the table's first use, which reads it under its own lock
	if j.KV == nil {
		return
	}
	if raw, _ := j.KV.GetKV(jobsKey); raw != "" {
		if err := json.Unmarshal([]byte(raw), &j.recs); err != nil {
			log.Printf("jobs: stored records unreadable, starting empty: %v", err)
			j.recs = nil
		}
	}
	if raw, _ := j.KV.GetKV(seenKey); raw != "" {
		var m map[string]savedSeen
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			log.Printf("jobs: stored seen classes unreadable, starting empty: %v", err)
		} else {
			now := j.now()
			for th, s := range m {
				if s.Class != "" && now.Sub(s.At) < SeenFor {
					j.seen[th], j.seenAt[th] = s.Class, s.At
				}
			}
		}
	}
}

func (j *Jobs) marshalSeenLocked(now time.Time) string {
	m := make(map[string]savedSeen, len(j.seen))
	for th, c := range j.seen {
		if c == "" {
			continue
		}
		at := j.seenAt[th]
		if j.holds[th] == nil && now.Sub(at) >= SeenFor {
			continue
		}
		m[th] = savedSeen{Class: c, At: at.UTC()}
	}
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

func (j *Jobs) saveSeen(now time.Time) {
	if j.KV == nil {
		return
	}
	j.saveMu.Lock()
	defer j.saveMu.Unlock()
	j.mu.Lock()
	raw := j.marshalSeenLocked(now)
	j.mu.Unlock()
	if err := j.KV.SetKV(seenKey, raw); err != nil {
		log.Printf("jobs: store seen: %v", err)
	}
}

// Saw tells the tracker that thread ran a heavy command of class (the gate
// hook's match); it names the thread's hold, if it has one now or gets one
// within the run. V0.instant-gate-hold: when thread's project is not cached
// yet, it asks Project outside j.mu so Qualify and ClassOf resolve
// "Project: class" before the next tick. A command named this way has no
// tool call, so it is taken as one that may still run (SawCall).
func (j *Jobs) Saw(thread, class string) { j.SawCall(thread, "", class, true) }

// SawCall is Saw for a Bash tool call toolUse (V0.job-class-own-calls):
// background says it may outlive its call. CallDone says when a foreground
// call ended, so a short helper beside a longer job does not take the job's
// hold as its own.
func (j *Jobs) SawCall(thread, toolUse, class string, background bool) {
	if j == nil || class == "" {
		return
	}
	j.mu.Lock()
	j.load()
	now := j.now()
	c := jobCall{id: toolUse, class: class, at: now, bg: background || toolUse == ""}
	if h := j.holds[thread]; h != nil {
		h.calls = j.keepLast(append(h.calls, c))
		h.class = h.owner()
		h.active = now
	} else {
		if j.pending == nil {
			j.pending = map[string][]jobCall{}
		}
		j.pending[thread] = j.keepLast(append(j.pending[thread], c))
	}
	j.seen[thread], j.seenAt[thread] = class, now
	_, known := j.projects[thread]
	j.publishLocked()
	j.mu.Unlock()
	if !known && j.Project != nil {
		p := j.Project(thread)
		j.mu.Lock()
		if j.projects == nil {
			j.projects = map[string]string{}
		}
		j.projects[thread] = p
		j.mu.Unlock()
	}
	j.saveSeen(now)
}

// CallDone says thread's tool call toolUse ended (V0.job-class-own-calls),
// also one the gate denied.
func (j *Jobs) CallDone(thread, toolUse string) {
	if j == nil || toolUse == "" {
		return
	}
	run := j.ownEnd(thread, toolUse) // before j.mu: it reads the cgroup
	j.mu.Lock()
	now := j.now()
	end := func(l []jobCall) {
		for i := len(l) - 1; i >= 0; i-- {
			if l[i].id == toolUse && l[i].end.IsZero() {
				l[i].end = now
				return
			}
		}
	}
	if h := j.holds[thread]; h != nil {
		end(h.calls)
		h.class = h.owner()
		j.publishLocked()
	}
	end(j.pending[thread])
	j.mu.Unlock()
	j.learn(run)
}

func (j *Jobs) keepLast(l []jobCall) []jobCall {
	if len(l) > keepCalls {
		closeOwn(l[:len(l)-keepCalls])
		l = l[len(l)-keepCalls:]
	}
	return l
}

func (j *Jobs) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

// busyAbove is how many cores above its baseline a holder must use to count
// as running its job (#174).
const busyAbove = 0.25

// Growth is how much thread's memory grew since its slot was granted, at
// the last reading (decision 0029 S2's memory guard); 0 without a hold.
func (j *Jobs) Growth(thread string) uint64 {
	if j == nil {
		return 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if h := j.holds[thread]; h != nil && h.mem > h.mem0 {
		return h.mem - h.mem0
	}
	return 0
}

// Active is when thread's hold last ran its job: its newest heavy command
// or a reading above its baseline; false without a hold (#174).
func (j *Jobs) Active(thread string) (time.Time, bool) {
	if j == nil {
		return time.Time{}, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	h := j.holds[thread]
	if h == nil {
		return time.Time{}, false
	}
	return h.active, true
}

// Records are the kept records, the oldest first.
func (j *Jobs) Records() []JobRecord {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.load()
	return slices.Clone(j.recs)
}

// Live is the class of thread's hold now; "" without one.
func (j *Jobs) Live(thread string) string {
	if j == nil {
		return ""
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if h := j.holds[thread]; h != nil {
		return h.class
	}
	return ""
}

// LiveThreads are the threads that hold a job now (V0.owner-host-busy).
func (j *Jobs) LiveThreads() []string {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]string, 0, len(j.holds))
	for th, h := range j.holds {
		if h != nil {
			out = append(out, th)
		}
	}
	return out
}

// Classes sums the records per class, the newest class first.
func (j *Jobs) Classes() []JobClass { return classes(j.Records()) }

func classes(recs []JobRecord) []JobClass {
	by := map[string]*JobClass{}
	walls := map[string][]float64{}
	var order []string
	for i := len(recs) - 1; i >= 0; i-- {
		r := recs[i]
		c := by[r.Class]
		if c == nil {
			c = &JobClass{Class: r.Class, Cores: r.Cores, Demand: r.Demand, Peak: r.Peak, At: r.End}
			by[r.Class] = c
			order = append(order, r.Class)
		}
		c.Runs++
		if len(walls[r.Class]) < 10 {
			walls[r.Class] = append(walls[r.Class], r.Wall)
		}
	}
	out := make([]JobClass, 0, len(order))
	for _, k := range order {
		c := by[k]
		c.Wall = median(walls[k])
		out = append(out, *c)
	}
	return out
}

// Reading is one cgroup's measures, read without j.mu (V0.147).
type Reading struct {
	CPU, stall       uint64
	Mem              uint64
	HasCPU, hasStall bool
}

func ReadCgroup(dir string) Reading {
	var r Reading
	r.CPU, r.HasCPU = ReadKey(filepath.Join(dir, "cpu.stat"), "usage_usec")
	if p, ok := ReadPSI(filepath.Join(dir, "cpu.pressure")); ok {
		r.stall, r.hasStall = p.someTotal, true
	}
	r.Mem = ReadBytes(filepath.Join(dir, "memory.current"))
	return r
}

// OpenPeak opens dir's memory.peak and resets it for this fd (kernel
// 6.12+): the fd then reads the job's own peak; nil without it, and the
// sampled maximum counts.
func OpenPeak(dir string) *os.File {
	f, err := os.OpenFile(filepath.Join(dir, "memory.peak"), os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	if _, err := f.WriteString("reset\n"); err != nil {
		f.Close()
		return nil
	}
	return f
}

// ended is a hold that ended, to be recorded without j.mu.
type ended struct {
	owner string
	h     *hold
}

// Tick follows the pool: a new holder gets its baseline, a holder still
// there its newest reading, a holder gone its record. rates are the
// threads' cores over the last read (the baseline); s is the host's
// slowdown now. V0.147: the cgroup files are read, the project asked and
// the records stored without j.mu, so j.mu is never held across I/O or a
// call out of the tracker (the engine's Tick asks Active under e.mu). Without
// a tree, trees are the threads' readings from their process trees (V0.process-tree-hosts).
func (j *Jobs) Tick(t *Tree, trees map[string]Reading, snap resource.Snapshot, rates map[string]*float64, s *float64, now time.Time) {
	now = now.UTC()
	dirOf := func(owner string) string {
		if t == nil {
			return ""
		}
		return t.ThreadDir(UnsafeChars.ReplaceAllString(owner, "_"))
	}
	// 1. Which holds are new (under j.mu, no I/O).
	j.mu.Lock()
	j.load()
	fresh := map[string]bool{}
	for _, sh := range snap.Held {
		if h := j.holds[sh.Owner]; h == nil || !h.since.Equal(sh.Since) {
			fresh[sh.Owner] = !j.markedLocked(sh)
		}
	}
	j.mu.Unlock()
	// 2. The readings and the new holds' peak fds (no lock).
	reads := map[string]Reading{}
	peaks := map[string]*os.File{}
	for _, sh := range snap.Held {
		dir := dirOf(sh.Owner)
		if dir == "" {
			if r, ok := trees[sh.Owner]; ok {
				reads[sh.Owner] = r
			}
			continue
		}
		reads[sh.Owner] = ReadCgroup(dir)
		if fresh[sh.Owner] {
			peaks[sh.Owner] = OpenPeak(dir)
		}
	}
	// 3. Apply (under j.mu, no I/O).
	var done []ended
	j.mu.Lock()
	live := map[string]bool{}
	for _, sh := range snap.Held {
		live[sh.Owner] = true
		h := j.holds[sh.Owner]
		if h != nil && !h.since.Equal(sh.Since) {
			delete(j.holds, sh.Owner) // released and taken again between two ticks
			h.class = h.owner()
			done = append(done, ended{sh.Owner, h})
			h = nil
		}
		r, hasDir := reads[sh.Owner]
		if h == nil {
			cls := ""
			if s, ok := j.seen[sh.Owner]; ok && now.Sub(j.seenAt[sh.Owner]) < SeenFor {
				cls = s
			}
			h = &hold{kind: sh.Kind, since: sh.Since, last: now, active: now, class: cls}
			// V0.job-class-own-calls: the commands run since the grant (or
			// still running) are the hold's.
			for _, c := range j.pending[sh.Owner] {
				if (c.live() || !c.end.Before(sh.Since)) && now.Sub(c.at) < SeenFor {
					h.calls = append(h.calls, c)
				} else {
					closeOwn([]jobCall{c})
				}
			}
			delete(j.pending, sh.Owner)
			h.class = h.owner()
			if r := rates[sh.Owner]; r != nil {
				h.base = min(*r, baselineMax)
			}
			j.holds[sh.Owner] = h
			if m, ok := j.marks[sh.Owner]; ok && j.markedLocked(sh) {
				// V0.admission-tidy: the baseline the gate took at the grant;
				// this tick's reading is the job's first.
				delete(j.marks, sh.Owner)
				h.baseline(m.r)
				h.last = m.at
				if m.peak != nil {
					h.peak, h.hasPeak = m.peak, true
				}
			} else {
				if f := peaks[sh.Owner]; f != nil {
					h.peak, h.hasPeak = f, true
					delete(peaks, sh.Owner)
				}
				if hasDir {
					h.baseline(r)
				}
				continue
			}
		}
		prevAt, prevCPU := h.last, h.cpu
		h.last = now
		if hasDir && !h.read { // the CLI had no reading at the grant
			h.baseline(r)
		} else if hasDir {
			if r.HasCPU && r.CPU >= prevCPU {
				u := r.CPU
				h.cpu = u
				if dt := now.Sub(prevAt).Seconds(); dt > 0 {
					h.rate, h.rateAt = float64(u-prevCPU)/1e6/dt, now
					if h.rate > h.base+busyAbove {
						h.active, h.busy = now, true
					}
				}
			}
			if r.hasStall {
				h.stall = r.stall
			}
			h.mem = r.Mem
			h.maxMem = max(h.maxMem, h.mem)
		}
		if s != nil {
			h.sSum += *s
			h.sN++
		}
	}
	for owner, h := range j.holds {
		if !live[owner] {
			delete(j.holds, owner)
			h.class = h.owner()
			done = append(done, ended{owner, h})
		}
	}
	seenDirty := false
	for owner, h := range j.holds {
		if h.class != "" && (j.seen[owner] != h.class || now.Sub(j.seenAt[owner]) >= SeenFor/2) {
			j.seen[owner], j.seenAt[owner] = h.class, now
			seenDirty = true
		}
	}
	for th, at := range j.seenAt {
		if !live[th] && now.Sub(at) >= SeenFor {
			delete(j.seen, th)
			delete(j.seenAt, th)
			delete(j.projects, th)
			closeOwn(j.pending[th])
			delete(j.pending, th)
			seenDirty = true
		}
	}
	for th, m := range j.marks {
		if now.Sub(m.at) >= markFor {
			delete(j.marks, th)
			if m.peak != nil {
				peaks[th+"\x00mark"] = m.peak // closed below, without j.mu
			}
		}
	}
	j.publishLocked()
	j.mu.Unlock()
	if seenDirty {
		j.saveSeen(now)
	}
	for _, f := range peaks {
		if f != nil {
			f.Close() // a concurrent tick made the hold first
		}
	}
	j.finish(done)
}

// markedLocked says thread sh's mark is the baseline of its hold: taken
// within markFor of the grant. Call it with j.mu held.
func (j *Jobs) markedLocked(sh resource.Holder) bool {
	m, ok := j.marks[sh.Owner]
	if !ok {
		return false
	}
	d := m.at.Sub(sh.Since)
	return d > -markFor && d < markFor
}

// baseline takes r as what the thread used before its job.
func (h *hold) baseline(r Reading) {
	h.read = true
	h.cpu0, h.cpu = r.CPU, r.CPU
	if r.hasStall {
		h.stall0, h.stall, h.hasStall = r.stall, r.stall, true
	}
	h.mem0, h.maxMem, h.mem = r.Mem, r.Mem, r.Mem
}

// finish makes the ended holds' records: the peak and the project are read
// without j.mu, the records added under it and stored after it.
func (j *Jobs) finish(done []ended) {
	if len(done) == 0 {
		return
	}
	var runs []measured
	for _, e := range done {
		r, ok := j.record(e.owner, e.h)
		o := e.h.ownerCall()
		closeOwn(e.h.calls)
		// V0.short-class: a command measured by itself has taught its class.
		if !ok || (o != nil && o.own != nil && o.own.done) {
			continue
		}
		runs = append(runs, measured{r, o != nil && o.bg && o.own != nil && !o.own.shared, false})
	}
	j.learn(runs)
}

// measured is a record and what it says of its class (learn.Run).
type measured struct {
	JobRecord
	own, shared bool
}

// learn keeps the records and teaches their classes, the I/O without j.mu.
func (j *Jobs) learn(ms []measured) {
	if len(ms) == 0 {
		return
	}
	recs := make([]JobRecord, len(ms))
	runs := make([]learn.Run, len(ms))
	for i, r := range ms {
		recs[i] = r.JobRecord
		runs[i] = learn.Run{Class: r.Class, Demand: r.Demand, Cores: r.Cores, Peak: r.Peak, Wall: r.Wall, Own: r.own, Shared: r.shared}
	}
	j.mu.Lock()
	j.load()
	j.recs = append(j.recs, recs...)
	if len(j.recs) > KeepJobs {
		j.recs = j.recs[len(j.recs)-KeepJobs:]
	}
	var raw []byte
	if j.KV != nil {
		raw, _ = json.Marshal(j.recs)
	}
	j.publishLocked()
	j.mu.Unlock()
	j.costs.Learn(runs...) // decision 0029 S3: the class's measures, no I/O under j.mu
	if j.OnLearn != nil {
		var classes []string
		for _, r := range recs {
			c := r.Class
			if r.Project != "" {
				c = strings.TrimPrefix(c, r.Project+": ")
			}
			if c != "" && !slices.Contains(classes, c) {
				classes = append(classes, c)
			}
		}
		if len(classes) > 0 {
			j.OnLearn(classes)
		}
	}
	if raw != nil {
		j.saveMu.Lock()
		defer j.saveMu.Unlock()
		if err := j.KV.SetKV(jobsKey, string(raw)); err != nil {
			log.Printf("jobs: store: %v", err)
		}
	}
}

// record is h's record; false for a hold of no length. Call it without j.mu:
// it reads h's peak fd and asks Project (the engine).
func (j *Jobs) record(owner string, h *hold) (JobRecord, bool) {
	peak := h.maxMem
	if h.peak != nil {
		peak = max(peak, peakOf(h.peak))
		h.peak.Close()
	}
	// The hold ends at its last reading while held: the pool does not say
	// when it was released, and a late tick would add idle time.
	end := h.last.UTC()
	if o := h.ownerCall(); o != nil && o.bg && o.own != nil && h.busy {
		// V0.short-class: the pool keeps a background job's hold up to
		// idleHold after its last work, which is not the job's wall.
		end = end.Add(-idleHold)
		if h.active.After(end) {
			end = h.active.UTC()
		}
	}
	wall := end.Sub(h.since).Seconds()
	if wall <= 0 {
		return JobRecord{}, false
	}
	cs := float64(h.cpu-h.cpu0)/1e6 - h.base*wall
	cs = max(0, cs)
	cores := cs / wall
	demand := cores
	if h.hasStall {
		stalled := float64(h.stall-h.stall0) / 1e6 / wall
		demand = cores / max(1-clamp01(stalled), 1/demandMax)
	} else if h.sN > 0 {
		// V0.admission-tidy, decision 0029 section 0 (d): without the cgroup's
		// CPU stall, what it got times the run's mean slowdown s, capped at 4×
		// (learn takes a factor over 3 at half weight).
		demand = cores * min(max(1, h.sSum/float64(h.sN)), demandMax)
	}
	r := JobRecord{
		Class: h.class, Thread: owner, Kind: h.kind, Start: h.since.UTC(), End: end,
		Wall: round2(wall), CoreSeconds: round2(cs), Cores: round2(cores), Demand: round2(demand),
	}
	if r.Class == "" {
		r.Class = h.kind
	}
	if j.Project != nil {
		if p := j.Project(owner); p != "" {
			r.Project = p
			r.Class = p + ": " + r.Class
		}
	}
	if peak > h.mem0 {
		r.Peak = peak - h.mem0
	}
	if h.sN > 0 {
		r.Slowdown = round2(h.sSum / float64(h.sN))
	}
	return r, true
}

// HoldLock takes the tracker's lock and gives back its release. A test of a
// reader (GET /api/load) holds it to show the reader never waits on the
// tracker.
func (j *Jobs) HoldLock() (release func()) {
	j.mu.Lock()
	return j.mu.Unlock
}

// JobsView is what GET /api/load shows of the tracker, published after
// each change so a read takes no lock (V0.147).
type JobsView struct {
	Classes []JobClass
	Live    map[string]string // thread → the class of its hold now
}

// publishLocked publishes the view; call it with j.mu held.
func (j *Jobs) publishLocked() {
	live := make(map[string]string, len(j.holds))
	for th, h := range j.holds {
		live[th] = h.class
	}
	j.view.Store(&JobsView{Classes: classes(j.recs), Live: live})
}

// View is the newest published view; never nil.
func (j *Jobs) View() *JobsView {
	if j == nil {
		return &JobsView{}
	}
	if v := j.view.Load(); v != nil {
		return v
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.load()
	j.publishLocked()
	return j.view.Load()
}
