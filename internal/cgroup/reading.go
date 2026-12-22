package cgroup

import (
	"os"
	"path/filepath"
)

// Reading is one cgroup's measures: its CPU time and CPU stall (µs) and its
// memory now.
type Reading struct {
	CPU, Stall       uint64
	Mem              uint64
	HasCPU, HasStall bool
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
