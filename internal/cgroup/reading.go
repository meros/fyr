package cgroup

import (
	"os"
	"path/filepath"
)

// Reading is one cgroup's measures: its CPU time and CPU stall (µs) and its
// memory now. Frozen (µs) is the time its work was frozen: a frozen task is
// not runnable, so it shows as no CPU stall, and a demand measured over that
// time leaves it out (V0.job-cpu-uncapped). Time a cpu.max throttled it does
// show as CPU stall, so it needs no reading of its own.
type Reading struct {
	CPU, Stall uint64
	Frozen     uint64
	Mem        uint64
	// Work is Mem less the page cache the kernel can drop at no cost
	// (inactive_file); 0 where it was not read apart (Working).
	Work             uint64
	HasCPU, HasStall bool
}

// Working is the reading's working set: Work, or Mem where only that is known.
func (r Reading) Working() uint64 {
	if r.Work == 0 {
		return r.Mem
	}
	return r.Work
}

// ReadCgroup reads dir's measures; a file that is missing leaves its part
// unset.
func ReadCgroup(dir string) Reading {
	var r Reading
	r.CPU, r.HasCPU = ReadKey(filepath.Join(dir, "cpu.stat"), "usage_usec")
	if p, ok := ReadPSI(filepath.Join(dir, "cpu.pressure")); ok {
		r.Stall, r.HasStall = p.SomeTotal, true
	}
	r.Mem = ReadBytes(filepath.Join(dir, "memory.current"))
	r.Work = r.Mem
	if in, ok := ReadKey(filepath.Join(dir, "memory.stat"), "inactive_file"); ok && in < r.Mem {
		r.Work -= in
	}
	r.Frozen = frozenUsec(dir)
	return r
}

// frozenUsec is the time dir's work was frozen: the longest frozen_usec
// (cgroup.stat.local, kernel 6.17+) of dir and its job/ and undeclared/
// leaves. A freeze of the thread freezes its leaves too, so the longest
// counts, not their sum. 0 on a kernel without it.
func frozenUsec(dir string) uint64 {
	var frozen uint64
	for _, d := range []string{dir, filepath.Join(dir, JobDir), filepath.Join(dir, undeclaredDir)} {
		if v, ok := ReadKey(filepath.Join(d, "cgroup.stat.local"), "frozen_usec"); ok {
			frozen = max(frozen, v)
		}
	}
	return frozen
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
