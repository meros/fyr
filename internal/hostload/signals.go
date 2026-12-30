package hostload

import (
	"os"
	"path/filepath"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
)

// refaulting is how much of the agents' page cache is read back within
// RefaultWindow at the rate since the last read (memory.stat's
// workingset_refault_file, in pages), in bytes; 0 on the first read, after a
// gap of over a minute, or without the key. on 19 Nov 16:02
// the headroom read 48 % while the agents sat at memory.high with a critical
// full stall, because the inactive_file it took off was refaulted as fast as
// the kernel dropped it. Call it with s.mu held.
func (s *Sampler) refaulting(stat string) uint64 {
	n, ok := cgroup.ReadKey(stat, "workingset_refault_file")
	if !ok {
		return 0
	}
	now := s.now()
	prev, at := s.refaults, s.refaultAt
	s.refaults, s.refaultAt = n, now
	gap := now.Sub(at)
	if at.IsZero() || gap <= 0 || gap > time.Minute || n < prev {
		return 0
	}
	rate := float64(n-prev) * float64(os.Getpagesize()) / gap.Seconds()
	return uint64(rate * cgroup.RefaultWindow.Seconds())
}

// signals fills l's decision 0029 fields; agentsMem is agents/memory.current
// (0 without the tree).
func (s *Sampler) signals(l *Load, proc string, agentsMem uint64) {
	_, avail, ok := cgroup.Meminfo(proc)
	var c resource.Capacity
	if ok {
		l.Provider = "proc"
		if s.Tree != nil {
			l.Provider = "cgroups"
		}
		c = cgroup.Capacity(s.Tree, proc, l.Cores, cgroup.MemoryShare)
	} else {
		var total uint64
		var stall cgroup.Stall
		if total, avail, stall, ok = cgroup.HostMemory(); !ok {
			return // no provider: the fields stay absent
		}
		l.Provider = "sysctl"
		c = resource.Capacity{CPU: float64(l.Cores), Memory: uint64(float64(total) * cgroup.MemoryShare)}
		l.MemoryStall = stall
	}
	l.Capacity = &c
	if c.Memory > 0 {
		h := float64(avail) / float64(c.Memory)
		if s.Tree != nil {
			// The working set: page cache the kernel drops first
			// (inactive_file) is not used memory; memory.current fills to
			// memory.high with it.
			ws := agentsMem
			stat := filepath.Join(s.Tree.AgentsDir(), "memory.stat")
			if inactive, ok := cgroup.ReadKey(stat, "inactive_file"); ok && inactive <= ws {
				ws -= inactive - min(inactive, s.refaulting(stat))
			}
			h = min(h, roomOf(c.Memory, ws))
			// V0.parent-memory-limit: a parent's limit (fyr.slice, shared
			// with the builds in fyr-batch.slice) binds the agents: what is
			// free is that limit less the parent's working set, the
			// siblings' included.
			if lim := s.Tree.MemoryLimit(); lim.Parent && lim.Bytes == c.Memory {
				h = min(h, roomOf(c.Memory, cgroup.WorkingSet(lim.Dir)))
			}
		}
		h = round2(clamp01(h)*1000) / 1000
		l.Headroom = &h
	}
	if s.Tree != nil {
		l.AgentsSwapFull = cgroup.SwapFull(s.Tree.AgentsDir())
	}
	if p, ok := cgroup.ReadPSI(filepath.Join(proc, "pressure", "memory")); ok && p.HasFull {
		f := p.Full
		l.MemoryPressure = &f
		l.MemoryStall = cgroup.StallLevel(f)
	}
	if s.Tree != nil {
		if p, ok := cgroup.ReadPSI(filepath.Join(s.Tree.AgentsDir(), "cpu.pressure")); ok {
			v := p.Some
			l.AgentsPressure = &v
		}
		if p, ok := cgroup.ReadPSI(filepath.Join(s.Tree.AgentsDir(), "memory.pressure")); ok && p.HasFull {
			l.AgentsMemoryStall = cgroup.StallLevel(p.Full)
			// a stall made by cgroups held at their
			// own memory.high is read from the others, while there is room
			// to lift their limits into.
			if o := s.ownLimits(s.Tree.AgentsDir(), p.Full); o != nil && l.Headroom != nil && *l.Headroom >= OwnLimitRoom {
				l.AgentsOwnLimits = o
				if o.Others < p.Full {
					l.AgentsMemoryStall = cgroup.StallLevel(o.Others)
				}
			}
		}
		// what oomd reads on the unit, and a warning near its
		// limit.
		if st, ok := s.Tree.UnitStall(); ok {
			l.UnitMemoryStall = &st
			s.Tree.NoteOomd(s.now(), st)
		}
		l.OomdLimit = s.Tree.OomdLimit()
	}
	l.DeskDisk, l.DeskMem = firstSome(s.DeskIO), firstSome(s.DeskMem)
	psiNow := l.AgentsPressure
	if psiNow == nil {
		psiNow = l.CPUPressure
	}
	l.Slowdown = s.Probe.Value(s.now(), psiNow)
}

// roomOf is the share of limit left above the working set ws, 0 when it is
// over.
func roomOf(limit, ws uint64) float64 {
	if limit == 0 || ws >= limit {
		return 0
	}
	return float64(limit-ws) / float64(limit)
}

// firstSome is some avg10 of the first pressure file that can be read, nil for none.
func firstSome(files []string) *float64 {
	for _, f := range files {
		if p, ok := cgroup.ReadPSI(f); ok {
			return &p.Some
		}
	}
	return nil
}
