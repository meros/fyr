package cgroup

// Decision 0029 section 0 (#185): what a host may give its agents (its
// capacity C) and the signals the slots read, each as a share or a level so
// the same rules hold on any host. A provider reads them: "cgroups" (a
// delegated cgroup v2 tree), "proc" (Linux /proc without the tree),
// "sysctl" (macOS: the probe and the kernel's memory figures) or none, which
// keeps the fixed count.

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// MemoryShare is the share of the RAM agents may use without a cgroup memory
// limit.
const MemoryShare = 0.8

// The memory stall levels from PSI memory full avg10, in percent. They are
// numbers, not the resource.Stall names ("elevated", "critical") they map to.
const (
	StallElevatedPct = 5.0
	StallCriticalPct = 10.0
)

// psi is one pressure file: the "some" and "full" lines' avg10 (percent)
// and total (µs stalled).
type psi struct {
	Some, Full           float64
	SomeTotal, FullTotal uint64
	HasFull              bool
}

func ReadPSI(path string) (psi, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return psi{}, false
	}
	var p psi
	ok := false
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		var avg float64
		var total uint64
		for _, w := range f[1:] {
			if v, found := strings.CutPrefix(w, "avg10="); found {
				avg, _ = strconv.ParseFloat(v, 64)
			} else if v, found := strings.CutPrefix(w, "total="); found {
				total, _ = strconv.ParseUint(v, 10, 64)
			}
		}
		switch f[0] {
		case "some":
			p.Some, p.SomeTotal, ok = avg, total, true
		case "full":
			p.Full, p.FullTotal, p.HasFull = avg, total, true
		}
	}
	return p, ok
}

// Meminfo reads /proc/Meminfo's MemTotal and MemAvailable in bytes.
func Meminfo(proc string) (total, avail uint64, ok bool) {
	f, err := os.Open(filepath.Join(proc, "meminfo"))
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), ":")
		n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
		switch k {
		case "MemTotal":
			total = n << 10
		case "MemAvailable":
			avail = n << 10
		}
	}
	return total, avail, total > 0
}

// cpuCount counts the CPUs of a cpuset list ("0-3,6"); 0 when empty.
func cpuCount(list string) int {
	n := 0
	for _, part := range strings.Split(strings.TrimSpace(list), ",") {
		if part == "" {
			continue
		}
		lo, hi, rng := strings.Cut(part, "-")
		a, err1 := strconv.Atoi(lo)
		if !rng {
			if err1 == nil {
				n++
			}
			continue
		}
		b, err2 := strconv.Atoi(hi)
		if err1 == nil && err2 == nil && b >= a {
			n += b - a + 1
		}
	}
	return n
}

// Capacity is C: the smallest of agents/cpu.max, the cpuset and the CPU
// count; the agents' effective memory limit (MemoryLimit: their own
// memory.high, else memory.max, or a parent's smaller memory.high), else
// share of the RAM.
func Capacity(t *Tree, proc string, cores int, share float64) resource.Capacity {
	c := resource.Capacity{CPU: float64(cores)}
	if t != nil {
		agents := t.agentsDir()
		if q := cpuMax(filepath.Join(agents, "cpu.max")); q > 0 && q < c.CPU {
			c.CPU = q
		}
		if b, err := os.ReadFile(filepath.Join(agents, "cpuset.cpus.effective")); err == nil {
			if n := cpuCount(string(b)); n > 0 && float64(n) < c.CPU {
				c.CPU = float64(n)
			}
		}
		c.Memory = t.MemoryLimit().Bytes
	}
	if c.Memory == 0 {
		if total, _, ok := Meminfo(proc); ok {
			c.Memory = uint64(float64(total) * share)
		}
	}
	return c
}

// MemLimit is the memory limit that binds the agents and the cgroup it is
// set on.
type MemLimit struct {
	// Bytes is the limit; 0 when no cgroup on the way sets one.
	Bytes uint64
	// Dir is the cgroup whose limit it is: the agents' own, or a parent's.
	Dir string
	// Parent: Dir is a parent of the agents' cgroup (fyr.slice above
	// fyr-agents.slice), whose limit its other children (builds in
	// fyr-batch.slice) share, so its working set counts theirs too.
	Parent bool
}

// MemoryLimit is the agents' effective memory limit (V0.parent-memory-limit):
// the agents' own memory.high (else memory.max), or the memory.high of a
// parent below the cgroupfs root when it is smaller. It is read on each
// call, since a host service may move a parent's limit at any time (lower
// while the screen is in use, higher while it is locked). "max" or no file
// sets nothing; with none set Bytes is 0. On a tie the agents' own binds.
func (t *Tree) MemoryLimit() MemLimit {
	if t == nil {
		return MemLimit{}
	}
	agents := t.agentsDir()
	l := MemLimit{Bytes: ReadBytes(filepath.Join(agents, "memory.high")), Dir: agents}
	if l.Bytes == 0 {
		l.Bytes = ReadBytes(filepath.Join(agents, "memory.max"))
	}
	// A Tree a test made by hand knows no mount: the agents' own only.
	for d := filepath.Dir(agents); t.fs != "" && strings.HasPrefix(d, t.fs+string(filepath.Separator)); d = filepath.Dir(d) {
		if n := ReadBytes(filepath.Join(d, "memory.high")); n > 0 && (l.Bytes == 0 || n < l.Bytes) {
			l = MemLimit{Bytes: n, Dir: d, Parent: true}
		}
	}
	return l
}

// WorkingSet is dir's memory.current less its inactive_file, the page
// cache the kernel drops first.
func WorkingSet(dir string) uint64 {
	ws := ReadBytes(filepath.Join(dir, "memory.current"))
	if in, ok := ReadKey(filepath.Join(dir, "memory.stat"), "inactive_file"); ok && in <= ws {
		ws -= in
	}
	return ws
}

// SwapFullShare is the share of agents/memory.swap.max at which the agents'
// swap counts as full.
const SwapFullShare = 0.9

// SwapFull says agents holds SwapFullShare of a set memory.swap.max in swap;
// false for "max", 0 or unreadable files.
func SwapFull(agents string) bool {
	limit := ReadBytes(filepath.Join(agents, "memory.swap.max"))
	if limit == 0 {
		return false
	}
	return float64(ReadBytes(filepath.Join(agents, "memory.swap.current"))) >= SwapFullShare*float64(limit)
}

// cpuMax reads a cpu.max file as cores; 0 for "max" or none.
func cpuMax(path string) float64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) != 2 || f[0] == "max" {
		return 0
	}
	q, _ := strconv.ParseFloat(f[0], 64)
	p, _ := strconv.ParseFloat(f[1], 64)
	if p <= 0 {
		return 0
	}
	return q / p
}

// Stall is the memory stall level.
type Stall string

// The memory stall levels.
const (
	StallOK    Stall = "ok"
	StallHigh  Stall = "elevated"
	StallWorst Stall = "critical"
)

// StallLevel names memory PSI full avg10.
func StallLevel(full float64) Stall {
	switch {
	case full >= StallCriticalPct:
		return StallWorst
	case full >= StallElevatedPct:
		return StallHigh
	}
	return StallOK
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

// RefaultWindow is how far ahead the read-back rate of the agents' page cache
// is taken as cache in use, as PSI's avg10.
const RefaultWindow = 10 * time.Second
