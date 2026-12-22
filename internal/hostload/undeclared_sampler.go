package hostload

import (
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

// detect feeds one tick's readings to the detector (V0.164) and names the
// command behind each flagged thread. The probe and the self-deploy are never
// read.
func (s *Sampler) detect(l Load) {
	if s.Detect == nil {
		return
	}
	cfg := learn.DefaultUndeclared
	if s.DetectConfig != nil {
		cfg = s.DetectConfig()
	}
	in := learn.DetectInput{Capacity: l.Capacity, Config: cfg, Admitted: map[string]bool{}, Queued: map[string]bool{}}
	if s.Slots != nil {
		if s.Slots.Off() {
			in.Config.Off = true // heavy jobs are off on this host
		} else {
			sn := s.Slots.Snapshot()
			for _, h := range sn.Held {
				in.Admitted[h.Owner] = true
			}
			for _, h := range sn.Waiting {
				in.Queued[h.Owner] = true
			}
		}
	}
	for _, t := range l.Threads {
		if t.ID == "probe" || t.ID == cgroup.DeployDir {
			continue
		}
		// V0.services-not-jobs: a service's memory is reserved, not undeclared work.
		work := t.Working - min(t.Working, s.Services.InCgroup(t.ID))
		in.Reads = append(in.Reads, learn.Reading{Thread: t.ID, CPU: t.CPU, Work: work})
	}
	if c := s.control(); c != nil {
		in.Gone = c.UndeclaredEmpty // V0.episode-frozen
	}
	s.Detect.Observe(s.now(), in)
	names := map[string]string{}
	for _, f := range s.Detect.Flags() {
		if s.Project != nil {
			names[f.Thread] = s.Project(f.Thread)
		}
		if root, ok := cgroup.Heaviest(s.Roots(f)); ok {
			s.Detect.SetCommand(f.Thread, cgroup.CommandOf(root, s.Groups.Bashes(f.Thread)))
		}
	}
	s.classify()
	if s.Project != nil { // V0.services-not-jobs: a service's wait reason names its thread too
		for _, id := range s.Services.Threads() {
			if _, ok := names[id]; !ok {
				names[id] = s.Project(id)
			}
		}
	}
	s.names.Store(&names)
}

// FlagNow flags the thread whose working set grew most at once (Detector.FlagNow,
// V0.freeze-fast-class-name) and names its command; "" when none is over the
// memory threshold.
func (s *Sampler) FlagNow() string {
	if s.Detect == nil {
		return ""
	}
	th := s.Detect.FlagNow(s.now())
	if th == "" {
		return ""
	}
	for _, f := range s.Detect.Flags() {
		if f.Thread != th {
			continue
		}
		if root, ok := cgroup.Heaviest(s.Roots(f)); ok {
			s.Detect.SetCommand(th, cgroup.CommandOf(root, s.Groups.Bashes(th)))
		}
	}
	return th
}

// Roots are the job roots of flag f's episode: from its cgroup, else from the
// process tree under its CLI (V0.process-tree-hosts). An episode over its
// memory threshold also takes the older work that holds a quarter of its
// memory or more (V0.freeze-old-work), so a long job is what is named and
// frozen, not the newest small process.
func (s *Sampler) Roots(f learn.Flag) []cgroup.Root {
	var minOld uint64
	if f.MemOver {
		minOld = max(f.Mem/4, 1)
	}
	cli := 0
	if s.CLIs != nil {
		cli = s.CLIs()[f.Thread]
	}
	var svc func(string) bool
	if s.Services != nil {
		svc = s.Services.IsService // V0.services-not-jobs
	}
	if s.Tree != nil {
		return cgroup.ReadRootsWith(s.Tree, s.Proc, f.Thread, f.FirstOver, cgroup.Elders{CLI: cli, Min: minOld, Service: svc})
	}
	if s.Trees == nil {
		return nil
	}
	t, ok := s.Trees.Table(s.now())
	if cli <= 0 || !ok {
		return nil
	}
	return t.RootsWith(cli, f.FirstOver.Add(-cgroup.RootGrace), minOld, svc)
}

// Undeclared lists the threads that run heavy work Fyr did not admit, for the
// pool's snapshot and the engine (V0.164); a published view, nothing is read.
func (s *Sampler) Undeclared() []resource.Undeclared {
	if s.Detect == nil {
		return nil
	}
	var out []resource.Undeclared
	sig := s.Signals()
	var classes map[string]flagClass
	if p := s.classes.Load(); p != nil {
		classes = *p
	}
	for _, f := range s.Detect.Flags() {
		u := resource.Undeclared{Thread: f.Thread, Name: s.nameOf(f.Thread), CPU: f.CPU, Mem: f.Mem, Since: f.Since, Command: f.Command,
			Paused: s.paused(f.Thread), Queued: f.Queued, OverCPU: f.OverCPU, OverMem: f.OverMem, Window: f.Window, MemOver: f.MemOver}
		if c, ok := classes[f.Thread]; ok && c.since.Equal(f.Since) {
			u.Class, u.Needle = c.class, c.needle
		}
		u.CPUPct, u.MemPct = func() (float64, float64) {
			c, m := resource.Need{CPU: f.CPU, Mem: f.Mem}.Shares(sig)
			return resource.Pct(c), resource.Pct(m)
		}()
		out = append(out, u)
	}
	return out
}

// ServiceExtras are the threads' running services' reservations for admission
// (V0.services-not-jobs), from the last tick.
func (s *Sampler) ServiceExtras() []resource.Extra {
	return s.Services.Extras(s.nameOf)
}

// nameOf is what a thread is called in a wait reason: its project or title,
// else "another thread" (never a raw thread id).
func (s *Sampler) nameOf(thread string) string {
	if p := s.names.Load(); p != nil && (*p)[thread] != "" {
		return (*p)[thread]
	}
	return "another thread"
}

// paused reports thread's work paused by its job control.
func (s *Sampler) paused(thread string) bool {
	if c := s.control(); c != nil {
		return c.Frozen(thread)
	}
	return false
}

// flagClass is the class of one flagged episode (V0.late-admission).
type flagClass struct {
	since         time.Time
	class, needle string
}

// classify names the class of each flagged episode once (ClassOf), on the
// tick and outside every lock: Undeclared is read under the pool's lock, and
// the class may read a package.json or a Makefile.
func (s *Sampler) classify() {
	if s.ClassOf == nil {
		return
	}
	var was map[string]flagClass
	if p := s.classes.Load(); p != nil {
		was = *p
	}
	now := map[string]flagClass{}
	for _, f := range s.Detect.Flags() {
		if c, ok := was[f.Thread]; ok && c.since.Equal(f.Since) && c.class != "" {
			now[f.Thread] = c
			continue
		}
		c := flagClass{since: f.Since}
		c.class, c.needle = s.ClassOf(f.Thread, f.Since, f.Command)
		now[f.Thread] = c
	}
	s.classes.Store(&now)
}
