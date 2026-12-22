package hostload

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/leftovers"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/procfs"
)

// V0.thread-load-header: the processes of one thread's cgroup (and its child
// cgroups: cli/, job/, undeclared/, a service's), read only when the owner
// opens the header's breakdown.

// ThreadProcs is the breakdown of one thread. Supported is false on a host
// without the cgroup tree (macOS, Linux without delegation): it has no list.
type ThreadProcs struct {
	Supported bool       `json:"supported"`
	At        time.Time  `json:"at"`
	Procs     []ProcLoad `json:"procs"`
}

// ProcLoad is the processes of one command in one cgroup leaf: their CPU in
// cores since the last read (nil before a second one), their memory (PSS,
// else RSS) and how many they are.
type ProcLoad struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Group   string   `json:"group,omitempty"` // the leaf under the thread's cgroup: "cli", "job", ...; "" for the cgroup itself
	Count   int      `json:"count"`
	CPU     *float64 `json:"cpu,omitempty"`
	Memory  uint64   `json:"memory"`
}

// procSample is one process's CPU ticks at a read; started tells a reused pid.
type procSample struct {
	ticks, started uint64
}

type procRead struct {
	at  time.Time
	cpu map[int]procSample
}

// procReads is the last read of each thread that was asked about.
type procReads struct {
	mu   sync.Mutex
	last map[string]procRead
}

// ProcGap is the pause between two reads when there is no recent one to
// compare with; a read older than ProcFresh is not compared with.
var (
	ProcGap   = 400 * time.Millisecond
	ProcFresh = time.Minute
)

// Procs reads thread's processes now.
func (s *Sampler) Procs(thread string) ThreadProcs {
	if s.Tree == nil {
		return ThreadProcs{At: s.now().UTC()}
	}
	proc := s.Proc
	if proc == "" {
		proc = "/proc"
	}
	name := cgroup.UnsafeChars.ReplaceAllString(thread, "_")
	members := map[int]string{} // pid → its leaf
	for _, c := range s.Tree.ThreadCgroups() {
		if c.Name == name {
			cgroupPids(c.Dir, "", members)
		}
	}
	sample := func() map[int]procSample {
		m := make(map[int]procSample, len(members))
		for pid := range members {
			if st, ok := procfs.ReadStat(proc, pid); ok {
				m[pid] = procSample{ticks: st.Ticks, started: st.Start}
			}
		}
		return m
	}
	s.procs.mu.Lock()
	prev, had := s.procs.last[thread]
	s.procs.mu.Unlock()
	now := s.now()
	if !had || now.Sub(prev.at) > ProcFresh || now.Sub(prev.at) < ProcGap/2 {
		if len(members) > 0 && ProcGap > 0 {
			prev = procRead{at: now, cpu: sample()}
			time.Sleep(ProcGap)
			now = s.now()
		} else {
			prev = procRead{}
		}
	}
	cur := sample()
	s.procs.mu.Lock()
	if s.procs.last == nil {
		s.procs.last = map[string]procRead{}
	}
	s.procs.last[thread] = procRead{at: now, cpu: cur}
	for id, r := range s.procs.last {
		if now.Sub(r.at) > ProcFresh {
			delete(s.procs.last, id)
		}
	}
	s.procs.mu.Unlock()

	gap := now.Sub(prev.at).Seconds()
	type key struct{ name, group string }
	byKey := map[key]*ProcLoad{}
	var order []key
	for pid, leaf := range members {
		c, ok := cur[pid]
		if !ok {
			continue // gone since the cgroup was read
		}
		argv := procfs.Argv(proc, pid)
		if len(argv) == 0 {
			continue // a kernel thread or gone
		}
		n := leftovers.ShortName(argv)
		k := key{n, leaf}
		p := byKey[k]
		if p == nil {
			p = &ProcLoad{Name: n, Command: cut(strings.Join(argv, " ")), Group: leaf}
			byKey[k] = p
			order = append(order, k)
		}
		p.Count++
		p.Memory += readPSS(proc, pid)
		if b, ok := prev.cpu[pid]; ok && b.started == c.started && c.ticks >= b.ticks && gap > 0 {
			v := float64(c.ticks-b.ticks) / cgroup.ClkTck / gap
			if p.CPU != nil {
				v += *p.CPU
			}
			p.CPU = &v
		} else if prev.cpu != nil && p.CPU == nil {
			z := 0.0 // new since the first read: what it used is not known, count it as none
			p.CPU = &z
		}
	}
	out := ThreadProcs{Supported: true, At: now.UTC(), Procs: make([]ProcLoad, 0, len(order))}
	for _, k := range order {
		p := *byKey[k]
		if p.CPU != nil {
			v := round2(*p.CPU)
			p.CPU = &v
		}
		out.Procs = append(out.Procs, p)
	}
	sort.SliceStable(out.Procs, func(i, j int) bool {
		a, b := out.Procs[i], out.Procs[j]
		ca, cb := cpuOr0(a.CPU), cpuOr0(b.CPU)
		if ca != cb {
			return ca > cb
		}
		if a.Memory != b.Memory {
			return a.Memory > b.Memory
		}
		return a.Name < b.Name
	})
	return out
}

func cpuOr0(c *float64) float64 {
	if c == nil {
		return 0
	}
	return *c
}

// cgroupPids adds the pids of dir and every cgroup under it to out, each with
// its leaf's path under the thread's cgroup.
func cgroupPids(dir, rel string, out map[int]string) {
	for _, pid := range cgroup.Pids(filepath.Join(dir, "cgroup.procs")) {
		out[pid] = rel
	}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.IsDir() {
			cgroupPids(filepath.Join(dir, e.Name()), filepath.Join(rel, e.Name()), out)
		}
	}
}

// readPSS is a process's proportional set size (its share of the pages it
// shares, so a browser's processes add up), else its RSS.
func readPSS(proc string, pid int) uint64 {
	f, err := os.Open(filepath.Join(proc, strconv.Itoa(pid), "smaps_rollup"))
	if err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "Pss:"); ok {
				v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB"))
				if n, err := strconv.ParseUint(v, 10, 64); err == nil {
					return n << 10
				}
			}
		}
	}
	return cgroup.ReadRSS(proc, pid)
}

// History is thread's last ten minutes, oldest first (V0.thread-load-header).
func (s *Sampler) History(thread string) []LoadPoint {
	return s.hist.of(cgroup.UnsafeChars.ReplaceAllString(thread, "_"))
}
