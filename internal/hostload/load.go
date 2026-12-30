package hostload

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/jobs"

	"github.com/meros/fyr/internal/services"

	"github.com/meros/fyr/internal/leftovers"

	"github.com/meros/fyr/internal/calmline"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/lockwatch"
	"github.com/meros/fyr/internal/sweep"
)

// Load is what GET /api/load answers for one host.
type Load struct {
	Host  string     `json:"host"`
	At    time.Time  `json:"at"`
	Cores int        `json:"cores"`
	Load  [3]float64 `json:"load"` // 1, 5 and 15 minutes
	// CPUPressure: /proc/pressure/cpu "some avg10", in percent; nil
	// without PSI.
	CPUPressure *float64 `json:"cpuPressure,omitempty"`
	Cgroups     bool     `json:"cgroups"`
	// CgroupLayout is where the agents run: "unit" is
	// fyr.service/agents/<thread>, "scope" a scope per thread in the
	// agents' slice; "" without cgroups.
	CgroupLayout cgroup.Layout `json:"cgroupLayout,omitempty"`
	Agents       *Use          `json:"agents,omitempty"`
	Threads      []ThreadLoad  `json:"threads"`
	// Heavy is the host's heavy jobs (in percent of the host), read fresh on
	// each Get; nil without a pool. Slots is the same, under its old name, for
	// older fronts for one release.
	Heavy *resource.Snapshot `json:"heavy,omitempty"`
	Slots *resource.Snapshot `json:"slots,omitempty"`

	// Decision 0029 S1 (#185), absent without a provider:
	// Provider reads the signals ("cgroups", "proc" or "sysctl"); Capacity is what
	// agents may use; Slowdown is s (1.0 idle), nil without a fresh probe;
	// Headroom is the share of Capacity.Memory left; MemoryPressure is PSI
	// memory full avg10 and MemoryStall its level (ok, elevated,
	// critical); AgentsPressure is agents/cpu.pressure some avg10;
	// AgentsMemoryStall is the level of agents/memory.pressure full avg10, absent without the tree.
	Provider          string             `json:"provider,omitempty"`
	Capacity          *resource.Capacity `json:"capacity,omitempty"`
	Slowdown          *float64           `json:"slowdown,omitempty"`
	Headroom          *float64           `json:"headroom,omitempty"`
	MemoryPressure    *float64           `json:"memoryPressure,omitempty"`
	MemoryStall       cgroup.Stall       `json:"memoryStall,omitempty"`
	AgentsPressure    *float64           `json:"agentsCpuPressure,omitempty"`
	AgentsMemoryStall cgroup.Stall       `json:"agentsMemoryStall,omitempty"`
	// AgentsOwnLimits: cgroups of the agents are held at their own
	// memory.high, and AgentsMemoryStall is read from the others; nil when none is.
	AgentsOwnLimits *OwnLimits `json:"agentsOwnLimits,omitempty"`
	// AgentsSwapFull: agents/memory.swap.current is at SwapFullShare of a
	// set memory.swap.max.
	AgentsSwapFull bool `json:"agentsSwapFull,omitempty"`
	// the unit's own memory.pressure full avg10 (what oomd
	// compares) and oomd's pressure limit on the unit, both in percent;
	// absent without the tree or without an oomd rule.
	UnitMemoryStall *float64 `json:"unitMemoryStall,omitempty"`
	OomdLimit       float64  `json:"oomdLimit,omitempty"`
	// DeskDisk is the owner's programs' io.pressure some avg10, in percent;
	// absent where it cannot be read apart from the agents' (V0.queue-fast-fair).
	DeskDisk *float64 `json:"deskDiskPressure,omitempty"`
	// HostBusy is the share of the host's cores busy since the last read (0
	// to 1; macOS: the 1-minute load per core), and HostIO the host's
	// io.pressure some avg10 in percent; nil when unread. A watch on a calm
	// host reads both (V0.watch-host-idle).
	HostBusy *float64 `json:"hostBusy,omitempty"`
	HostIO   *float64 `json:"hostIoPressure,omitempty"`
	// DeskMem is their memory.pressure some avg10, for the guard and its log
	// (V0.no-freeze-with-room).
	DeskMem *float64 `json:"-"`
	// Jobs: the measured slot holds per class, the newest first.
	Jobs []jobs.JobClass `json:"jobs,omitempty"`
	// the suggested heavy jobs, the ones the owner added, and the
	// thresholds of "undeclared".
	HeavyAdded         []resource.Added      `json:"heavyAdded,omitempty"`
	UndeclaredSettings *learn.UndeclaredView `json:"undeclaredSettings,omitempty"`
	// the classes the owner marked rerunnable.
	Rerun *learn.RerunView `json:"rerun,omitempty"`
	// the leftover processes past their grace, and the temporary
	// folders listed for the owner (settled threads' worktrees).
	Leftovers []leftovers.Leftover `json:"leftovers,omitempty"`
	Temps     []sweep.Temp         `json:"temps,omitempty"`
	// ServicePatterns: the host's service patterns.
	ServicePatterns []resource.ServicePattern `json:"servicePatterns,omitempty"`
	// Invariants: load and thread invariants when Slots/Guard is absent.
	Invariants *resource.Invariants `json:"invariants,omitempty"`
	// Queue is the host's one queue of heavy jobs: every
	// job that runs, is paused, or waits, with its state, reason, place and
	// estimated wait; nil without a pool.
	Queue []resource.QueueEntry `json:"queue,omitempty"`
	// Calm is the line of work that waits for a calm host, who has the quiet
	// first (V0.calm-line-view); absent when nobody waits.
	Calm []calmline.View `json:"calm,omitempty"`
}

// Use is agents/ as a whole.
type Use struct {
	CPU       *float64 `json:"cpu,omitempty"` // cores, nil on the first read
	CPUMax    float64  `json:"cpuMax"`        // cores, 0 without a cap
	Memory    uint64   `json:"memory"`
	MemoryMax uint64   `json:"memoryMax"` // 0 without a limit
	// Working is the working set, memory.current less inactive_file: what
	// the guard's wake rule reads, since the kernel drops inactive cache at
	// no cost (V0.guard-wake-working-set). Memory stays the raw reading.
	Working uint64 `json:"-"`
}

// ThreadLoad is one cgroup under agents/: a thread's id, or "self-deploy".
type ThreadLoad struct {
	ID     string   `json:"id"`
	CPU    *float64 `json:"cpu,omitempty"` // cores, nil on the first read
	Memory uint64   `json:"memory"`
	// Decision 0029 S1: the cgroup's cpu.pressure some avg10, its
	// memory.peak, and the class of the job its slot runs now.
	CPUPressure *float64 `json:"cpuPressure,omitempty"`
	Peak        uint64   `json:"peak,omitempty"`
	// Working is the working set, memory.current less inactive_file:
	// what the undeclared-work detector reads; Memory stays the raw reading.
	Working uint64 `json:"-"`
	// Used is the process tree's CPU time so far, on a host without cgroups.
	Used time.Duration `json:"-"`
	Job  string        `json:"job,omitempty"`
	// Paused: the memory guard froze this thread's job (decision 0029 S5).
	Paused bool `json:"paused,omitempty"`
	// Services: its running services.
	Services []services.Service `json:"services,omitempty"`
}

// Pool is the slot pool as the load reads it (the
// mechanism names the policy's pool by what it reads, not by its package);
// *slots.Pool is one.
type Pool interface {
	Off() bool
	N() int
	Snapshot() resource.Snapshot
	View() resource.Snapshot
}

// AddedBook is the book of heavy commands Fyr learned or the owner added;
// *heavy.Book is one.
type AddedBook interface{ Added() []resource.Added }

// ServiceBook is the host's service patterns; *heavy.Services is one.
type ServiceBook interface {
	List() []resource.ServicePattern
}

// MinGap is how often the host reads at most; a client asks every 5 s.
const MinGap = 2 * time.Second

// Sampler reads the load when asked, at most every MinGap; a CPU figure is
// the cgroup's usage_usec between this read and the one before.
type Sampler struct {
	Tree *cgroup.Tree
	Proc string // default /proc
	// DeskIO are io.pressure files, the first that can be read counts: the
	// owner's own programs (cgroup.DesktopIO). None: the disk is not read.
	DeskIO []string
	// DeskMem are their memory.pressure files (cgroup.DesktopMemory), read
	// the same way.
	DeskMem []string
	Cores   int // default runtime.NumCPU()
	Now     func() time.Time
	Slots   Pool // optional
	// Decision 0029 S1: the slowdown probe and the job records; optional.
	Probe *cgroup.Slowdown
	Jobs  *jobs.Jobs
	// Groups keeps the holders' jobs in their own cgroups (S5); optional.
	Groups *cgroup.JobGroups
	// Control is the job control the sampler ticks and asks what is paused:
	// Groups with the cgroup tree, ProcStops without; nil
	// is Groups.
	Control cgroup.Control
	// the detector of undeclared heavy work, its settings (nil is the
	// defaults) and, on a host without the cgroup tree, the reader of the
	// process tree under each thread's CLI (CLIs says each thread's pid; each
	// Tick asks it, so a read of the load calls nothing out).
	Detect       *learn.Detector
	DetectConfig func() learn.UndeclaredConfig
	Settings     *learn.UndeclaredSettings  // GET /api/load shows it
	Rerun        *learn.RerunClasses        // GET /api/load shows it
	Book         AddedBook                  // the suggestions and added patterns GET /api/load shows
	Project      func(thread string) string // a thread's project name, asked outside every lock
	names        atomic.Pointer[map[string]string]
	Trees        *cgroup.TreeReader
	CLIs         func() map[string]int
	clis         atomic.Pointer[map[string]int]
	// the leftover tracker and the temp sweep; optional.
	Leftovers *leftovers.Leftovers
	Temps     *sweep.Temps
	// the threads' services and the host's patterns; optional.
	Services    *services.Services
	ServiceBook ServiceBook
	// invariant view fallback when slots are off.
	Invariants func() *resource.Invariants
	// Queue is the host's heavy jobs in one order (the
	// engine's HeavyQueue); Get adds each one's memory and wait estimate.
	Queue func() []resource.QueueEntry
	// Calm is the calm line (the engine's); optional.
	Calm func() []calmline.View
	// OnCritical runs when a host without cgroups (macOS, Linux without
	// delegation) reads a critical memory stall on Tick, waking the guard
	// immediately as the PSI trigger does with cgroups. Optional.
	OnCritical func()
	// ClassOf is the heavy class of thread's flagged work since start, and the
	// text its processes are found by (heavy.Calls.Class);
	// asked once per episode on the tick, outside every lock, until it names
	// one. Optional.
	ClassOf func(thread string, start time.Time, command string) (class, needle string)
	classes atomic.Pointer[map[string]flagClass]

	mu     lockwatch.Mutex
	pub    atomic.Pointer[Load] // the last read, for readers that must not wait
	trig   atomic.Int64         // the PSI trigger's last firing, unix ns; 0 for none
	at     time.Time
	last   Load
	usage  map[string]uint64 // cgroup name ("" is agents/) → usage_usec at `at`
	cached bool
	// cpuPrev: the host's /proc/stat at the last read (cpuSeen once read).
	cpuPrev cpuTimes
	cpuSeen bool
	// limits: each cgroup of the agents at the last read
	limits map[string]limitSeen
	// refaults: the agents' workingset_refault_file at refaultAt
	refaults  uint64
	refaultAt time.Time
	// critNoted / wasCrit: rate-limit OnCritical to entry into StallWorst or once per TriggerFresh.
	critNoted time.Time
	wasCrit   bool
	// each thread's last ten minutes, and the last
	// process read of each thread the header asked about.
	hist  loadHistory
	procs procReads
}

// Get returns the load, read now or at most MinGap ago; the slots and the
// live jobs are always the newest the pool and the tracker published.
// Get never waits on a lock another path can hold across I/O or a
// call out: while a read of the machine runs it answers the last one, and
// the pool and the tracker are read from their published views.
func (s *Sampler) Get() Load {
	l := s.base()
	if s.Slots != nil && !s.Slots.Off() {
		sn := s.Slots.View()
		l.Heavy, l.Slots = &sn, &sn
	}
	if s.Invariants != nil && (l.Slots == nil || l.Slots.Guard == nil || l.Slots.Guard.Invariants == nil) {
		l.Invariants = s.Invariants()
	}
	if s.Book != nil && l.Provider != "" {
		l.HeavyAdded = s.Book.Added()
	}
	if s.Settings != nil && l.Provider != "" {
		v := s.Settings.View()
		l.UndeclaredSettings = &v
	}
	if s.Rerun != nil && l.Provider != "" {
		v := s.Rerun.View()
		l.Rerun = &v
	}
	if s.Leftovers != nil {
		l.Leftovers = s.Leftovers.View()
	}
	if s.ServiceBook != nil && l.Provider != "" {
		l.ServicePatterns = s.ServiceBook.List()
	}
	if s.Services != nil {
		th := make([]ThreadLoad, len(l.Threads))
		for i, t := range l.Threads {
			t.Services = s.Services.Of(t.ID)
			th[i] = t
		}
		l.Threads = th
	}
	if s.Temps != nil {
		l.Temps = s.Temps.View()
	}
	if s.Jobs != nil {
		v := s.Jobs.View()
		l.Jobs = v.Classes
		// Decision 0029 S3, each class's need on this host now, as
		// percentages of it (CPU and memory); Cost is the old one number.
		if l.Capacity != nil && s.Slots != nil && !s.Slots.Off() {
			host := resource.Signals{Provider: l.Provider, CPU: l.Capacity.CPU, Memory: l.Capacity.Memory}
			for i, c := range l.Jobs {
				if lr, ok := s.Jobs.Learned(c.Class); ok {
					need := resource.NeedOfLearned(lr, host, s.Slots.N())
					cpu, mem := need.Shares(host)
					l.Jobs[i].CPUPct, l.Jobs[i].MemPct = resource.Pct(cpu), resource.Pct(mem)
					l.Jobs[i].Cost = float64(int(max(cpu, mem)*float64(s.Slots.N())*100+0.5)) / 100
					l.Jobs[i].Learned = lr.Runs
				}
			}
		}
		th := make([]ThreadLoad, len(l.Threads))
		for i, t := range l.Threads {
			t.Job = v.Live[t.ID]
			t.Paused = s.paused(t.ID)
			th[i] = t
		}
		l.Threads = th
	}
	if s.Queue != nil {
		l.Queue = s.queue(l)
	}
	if s.Calm != nil {
		l.Calm = s.Calm()
	}
	return l
}

// queue is the host's heavy jobs with each running one's memory and each
// waiting one's estimated wait: the running jobs end after
// their class's learned wall time, and the waiting ones take the lanes the
// running ones hold, one after another.
func (s *Sampler) queue(l Load) []resource.QueueEntry {
	q := s.Queue()
	mem := make(map[string]uint64, len(l.Threads))
	for _, t := range l.Threads {
		mem[t.ID] = t.Memory
	}
	lanes := 0
	for i := range q {
		if q[i].State == resource.QueueRunning || q[i].State == resource.QueuePaused {
			if m := mem[q[i].Thread]; m > 0 {
				q[i].Mem = m
			}
		}
		if q[i].State == resource.QueueRunning {
			lanes++
		}
	}
	wall := func(class string) float64 {
		if s.Jobs == nil {
			return 0
		}
		lr, ok := s.Jobs.Learned(class)
		if !ok {
			return 0
		}
		return lr.WallP90()
	}
	resource.EstimateWaits(q, wall, lanes, s.now())
	return q
}

// base is the machine's load: read now if no read runs, else the last.
func (s *Sampler) base() Load {
	if p := s.pub.Load(); p != nil {
		if !s.mu.TryLock() {
			return *p
		}
		s.mu.Unlock()
	}
	return s.get()
}

func (s *Sampler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Tick reads the load and follows the slot holds (decision 0029 S1); the
// host calls it every ProbeEvery, whether or not a client asks.
func (s *Sampler) Tick() {
	if s.Trees != nil && s.CLIs != nil {
		c := s.CLIs()
		s.clis.Store(&c)
	}
	l := s.get()
	s.hist.add(l.Threads, s.now())
	if s.Services != nil { // before the detector, which leaves them out
		ids := make([]string, 0, len(l.Threads))
		for _, t := range l.Threads {
			ids = append(ids, t.ID)
		}
		s.Services.Tick(s.Tree, ids)
	}
	s.detect(l)
	if s.Tree == nil && s.OnCritical != nil {
		now := s.now()
		if l.MemoryStall == cgroup.StallWorst {
			if !s.wasCrit || now.Sub(s.critNoted) >= resource.TriggerFresh {
				s.wasCrit, s.critNoted = true, now
				s.OnCritical()
			}
		} else {
			s.wasCrit = false
		}
	}
	s.Tree.ReclaimCache(s.now())              // cache goes before memory.high throttles a task
	s.Tree.SplitThreads()                     // each thread's CLI in its cli/ leaf
	s.Tree.ApplyThreadBudget(s.threadHolds()) // decision 0032 slice 3, a floating share per thread
	if s.Jobs == nil || s.Slots == nil || s.Slots.Off() {
		return
	}
	// Decision 0029 S3: the project names ClassOf reads under the pool's
	// lock, asked here outside every lock, before JobGroups.Tick sizes holds.
	snap := s.Slots.Snapshot()
	owners := make([]string, 0, len(snap.Held)+len(snap.Waiting))
	for _, h := range snap.Held {
		owners = append(owners, h.Owner)
	}
	for _, h := range snap.Waiting {
		owners = append(owners, h.Owner)
	}
	s.Jobs.RefreshProjects(owners)
	// Decision 0029 S5: the holders' jobs in their own cgroups.
	if c := s.control(); c != nil {
		held := make([]string, 0, len(snap.Held))
		for _, h := range snap.Held {
			if !h.Priority {
				held = append(held, h.Owner)
			}
		}
		c.Tick(held)
	}
	rates := map[string]*float64{}
	var trees map[string]cgroup.Reading
	at := s.now()
	if s.Tree == nil {
		trees, at = map[string]cgroup.Reading{}, l.At // the readings are of that read
	}
	for _, t := range l.Threads {
		rates[t.ID] = t.CPU
		if trees != nil {
			trees[t.ID] = cgroup.Reading{CPU: uint64(t.Used.Microseconds()), HasCPU: true, Mem: t.Working}
		}
	}
	s.Jobs.Tick(s.Tree, trees, s.Slots.Snapshot(), rates, l.Slowdown, at)
}

// readTrees fills the threads and the agents' sum from the process trees.
func (s *Sampler) readTrees(l *Load, now time.Time) {
	clis := s.clis.Load()
	if s.Trees == nil || clis == nil {
		return
	}
	a := &Use{}
	sum, some := 0.0, false
	for _, rd := range s.Trees.Read(now, *clis) {
		t := ThreadLoad{ID: rd.Thread, Memory: rd.Work, Working: rd.Work, Used: rd.Used}
		if rd.CPU != nil {
			c := round2(*rd.CPU)
			t.CPU = &c
			sum, some = sum+c, true
		}
		a.Memory += rd.Work
		a.Working += rd.Work
		l.Threads = append(l.Threads, t)
	}
	if some {
		c := round2(sum)
		a.CPU = &c
	}
	l.Agents = a
}

// TreeCPUTime is thread's process tree's CPU time at the last read; false
// without one (the quiet wait of a host without cgroups).
func (s *Sampler) TreeCPUTime(thread string) (time.Duration, bool) {
	p := s.pub.Load()
	if p == nil {
		return 0, false
	}
	for _, t := range p.Threads {
		if t.ID == thread {
			return t.Used, true
		}
	}
	return 0, false
}

// threadHolds are the threads holding a slot now.
func (s *Sampler) threadHolds() map[string]bool {
	if s.Slots == nil || s.Slots.Off() {
		return nil
	}
	out := map[string]bool{}
	for _, h := range s.Slots.Snapshot().Held {
		out[h.Owner] = true
	}
	return out
}

// Signals are the measures admission reads (decision 0029 S2): the last
// published read (admission runs under the pool's lock, so it does
// no I/O; the sampler's tick reads every ProbeEvery). The first call reads.
func (s *Sampler) Signals() resource.Signals {
	var l Load
	if p := s.pub.Load(); p != nil {
		l = *p
	} else {
		l = s.get()
	}
	sig := resource.Signals{Provider: l.Provider, Slowdown: l.Slowdown, Headroom: l.Headroom, Stall: resource.Stall(l.MemoryStall), AgentsStall: resource.Stall(l.AgentsMemoryStall), SwapFull: l.AgentsSwapFull,
		UnitStall: l.UnitMemoryStall, OomdLimit: l.OomdLimit, DeskDisk: l.DeskDisk, DeskMem: l.DeskMem,
		HostBusy: l.HostBusy, HostIO: l.HostIO, CPUPressure: l.CPUPressure}
	if l.Capacity != nil {
		sig.CPU, sig.Memory = l.Capacity.CPU, l.Capacity.Memory
	}
	if l.Agents != nil {
		sig.AgentsMem = l.Agents.Working
	}
	// a fresh trigger is a critical stall for
	// admission's hold and the guard alike, whatever avg10 says yet.
	if o := l.AgentsOwnLimits; o != nil {
		sig.OwnLimits, sig.AgentsFull = o.HeldNames(), &o.Full
	}
	if ns := s.trig.Load(); ns != 0 {
		sig = sig.Fresh(time.Unix(0, ns), s.now())
	}
	return sig
}

// Triggered notes that the PSI trigger on the agents' memory.pressure fired
// now: for resource.TriggerFresh Signals reads the agents' stall as critical.
func (s *Sampler) Triggered() {
	s.trig.Store(s.now().UnixNano())
}

// ThreadMemory is thread's working set at the last read (its cgroup less
// its inactive page cache, or its process tree); 0 when unknown. The guard
// keeps what a job held when it froze it, and measures it the way it
// measures the agents (V0.guard-wake-working-set).
func (s *Sampler) ThreadMemory(thread string) uint64 {
	p := s.pub.Load()
	if p == nil {
		return 0
	}
	for _, t := range p.Threads {
		if t.ID == thread {
			return t.Working
		}
	}
	return 0
}

// Baseline takes thread's job baseline at the gate's grant:
// its cgroup read now and its memory.peak reset now, or on a host without the
// tree its last reading. The tracker's next tick makes the hold from it.
func (s *Sampler) Baseline(thread string) {
	if s.Jobs == nil {
		return
	}
	if s.Tree != nil {
		dir := s.Tree.ThreadDir(cgroup.UnsafeChars.ReplaceAllString(thread, "_"))
		s.Jobs.Mark(thread, cgroup.ReadCgroup(dir), cgroup.OpenPeak(dir), s.now())
		return
	}
	p := s.pub.Load()
	if p == nil {
		return
	}
	for _, t := range p.Threads {
		if t.ID == thread {
			s.Jobs.Mark(thread, cgroup.Reading{CPU: uint64(t.Used.Microseconds()), HasCPU: true, Mem: t.Working}, nil, p.At)
		}
	}
}

// Run ticks until ctx ends.
func (s *Sampler) Run(ctx context.Context) {
	t := time.NewTicker(cgroup.ProbeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Tick()
		}
	}
}

// get reads the machine and the cgroups at most every MinGap.
func (s *Sampler) get() Load {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.cached && now.Sub(s.at) < MinGap {
		return s.last
	}
	proc := s.Proc
	if proc == "" {
		proc = "/proc"
	}
	l := Load{At: now.UTC(), Cores: s.Cores, Threads: []ThreadLoad{}}
	if l.Cores == 0 {
		l.Cores = runtime.NumCPU()
	}
	if b, err := os.ReadFile(filepath.Join(proc, "loadavg")); err == nil {
		f := strings.Fields(string(b))
		for i := 0; i < 3 && i < len(f); i++ {
			l.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	} else if la, ok := cgroup.HostLoadavg(); ok {
		l.Load = la
	}
	if b, err := os.ReadFile(filepath.Join(proc, "pressure", "cpu")); err == nil {
		for _, w := range strings.Fields(strings.SplitN(string(b), "\n", 2)[0]) {
			if v, ok := strings.CutPrefix(w, "avg10="); ok {
				if p, err := strconv.ParseFloat(v, 64); err == nil {
					l.CPUPressure = &p
				}
			}
		}
	}
	usage := map[string]uint64{}
	gap := now.Sub(s.at)
	s.hostBusy(&l, proc, s.cached && gap > 0 && gap <= time.Minute)
	cpu := func(name string, u uint64) *float64 {
		usage[name] = u
		prev, ok := s.usage[name]
		if !ok || !s.cached || gap <= 0 || gap > time.Minute || u < prev {
			return nil
		}
		c := float64(u-prev) / float64(gap.Microseconds())
		c = float64(int(c*100+0.5)) / 100
		return &c
	}
	if s.Tree != nil {
		l.Cgroups = true
		l.CgroupLayout = s.Tree.Layout()
		agents := s.Tree.AgentsDir()
		a := &Use{Memory: cgroup.ReadBytes(filepath.Join(agents, "memory.current")), MemoryMax: cgroup.ReadBytes(filepath.Join(agents, "memory.max"))}
		a.Working = a.Memory
		if in, ok := cgroup.ReadKey(filepath.Join(agents, "memory.stat"), "inactive_file"); ok && in <= a.Memory {
			a.Working -= in
		}
		if u, ok := cgroup.ReadKey(filepath.Join(agents, "cpu.stat"), "usage_usec"); ok {
			a.CPU = cpu("", u)
		}
		if b, err := os.ReadFile(filepath.Join(agents, "cpu.max")); err == nil {
			f := strings.Fields(string(b))
			if len(f) == 2 && f[0] != "max" {
				q, _ := strconv.ParseFloat(f[0], 64)
				p, _ := strconv.ParseFloat(f[1], 64)
				if p > 0 {
					a.CPUMax = q / p
				}
			}
		}
		l.Agents = a
		seen := map[string]int{}
		for _, c := range s.Tree.ThreadCgroups() {
			d := c.Dir
			t := ThreadLoad{ID: c.Name, Memory: cgroup.ReadBytes(filepath.Join(d, "memory.current")), Peak: cgroup.ReadBytes(filepath.Join(d, "memory.peak"))}
			t.Working = t.Memory
			if in, ok := cgroup.ReadKey(filepath.Join(d, "memory.stat"), "inactive_file"); ok && in <= t.Memory {
				t.Working -= in
			}
			if u, ok := cgroup.ReadKey(filepath.Join(d, "cpu.stat"), "usage_usec"); ok {
				t.CPU = cpu(filepath.Base(d), u)
			}
			if p, ok := cgroup.ReadPSI(filepath.Join(d, "cpu.pressure")); ok {
				v := p.Some
				t.CPUPressure = &v
			}
			// A thread with two cgroups (a handover, deploy commands, one
			// from before the switch to scopes) is one row: their sum.
			if i, ok := seen[c.Name]; ok {
				l.Threads[i] = addThreadLoad(l.Threads[i], t)
				continue
			}
			seen[c.Name] = len(l.Threads)
			l.Threads = append(l.Threads, t)
		}
		sort.Slice(l.Threads, func(i, j int) bool { return l.Threads[i].ID < l.Threads[j].ID })
	} else {
		s.readTrees(&l, now)
	}
	var agentsMem uint64
	if l.Agents != nil {
		agentsMem = l.Agents.Memory
	}
	s.signals(&l, proc, agentsMem)
	s.at, s.usage, s.last, s.cached = now, usage, l, true
	pub := l
	s.pub.Store(&pub)
	return l
}

// control is Control, else Groups; nil when neither is set.
func (s *Sampler) control() cgroup.Control {
	if s.Control != nil {
		return s.Control
	}
	if s.Groups != nil {
		return s.Groups
	}
	return nil
}

// addThreadLoad is two cgroups of one thread as one reading.
func addThreadLoad(a, b ThreadLoad) ThreadLoad {
	a.Memory += b.Memory
	a.Working += b.Working
	a.Peak = max(a.Peak, b.Peak)
	if a.CPU == nil {
		a.CPU = b.CPU
	} else if b.CPU != nil {
		c := *a.CPU + *b.CPU
		a.CPU = &c
	}
	if a.CPUPressure == nil || (b.CPUPressure != nil && *b.CPUPressure > *a.CPUPressure) {
		a.CPUPressure = b.CPUPressure
	}
	return a
}
