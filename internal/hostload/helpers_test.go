package hostload

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

// fakeFS is a cgroupfs with the unit delegated: the controllers are there,
// the unit holds the launcher (111) and fyrd (the test's pid).
func fakeFS(t *testing.T, self string) (cgroup.Options, *logs) {
	t.Helper()
	dir := t.TempDir()
	fs := filepath.Join(dir, "cgroup")
	write(t, filepath.Join(fs, unit, "cgroup.controllers"), "cpuset cpu io memory pids\n")
	write(t, filepath.Join(fs, unit, "cgroup.procs"), fmt.Sprintf("111\n%d\n", os.Getpid()))
	write(t, filepath.Join(fs, unit, "cgroup.subtree_control"), "")
	selfFile := filepath.Join(dir, "self-cgroup")
	write(t, selfFile, self)
	l := &logs{}
	return cgroup.Options{
		Budget: cgroup.Budget{Enable: true, ServerMemoryLow: "1G", AgentsCPUMax: "400000 100000",
			AgentsMemoryHigh: "13G", AgentsMemoryMax: "14G", AgentsMemorySwapMax: "16G"},
		FS: fs, Self: selfFile, PID: os.Getpid(), Logf: l.logf,
		Probe: func(string) error { return nil },
	}, l
}

const unit = "system.slice/fyr.service"

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func memPSI(full float64) string {
	return fmt.Sprintf("some avg10=%.2f avg60=0.00 avg300=0.00 total=1\nfull avg10=%.2f avg60=0.00 avg300=0.00 total=1\n", full, full)
}

func countNear(lines []string) int {
	n := 0
	for _, s := range lines {
		if strings.Contains(s, "near oomd's limit") {
			n++
		}
	}
	return n
}

// scopeFS is a host with the module's slice: fyrd's unit is not delegated
// (no controllers to split), and the probe lands in the slice.
func scopeFS(t *testing.T, delegated bool) (cgroup.Options, *logs, *[]string) {
	t.Helper()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	if !delegated {
		os.Chmod(filepath.Join(o.FS, unit), 0o555)
		t.Cleanup(func() { os.Chmod(filepath.Join(o.FS, unit), 0o755) })
	}
	write(t, filepath.Join(o.FS, slice, "memory.current"), "1000")
	o.AgentsSlice = "fyr-agents.slice"
	o.SystemdRun = "/run/sw/bin/systemd-run"
	o.OomAdj = filepath.Join(t.TempDir(), "oom_score_adj")
	write(t, o.OomAdj, "-500")
	o.ScopeProbe = func(prefix []string) (string, string, error) {
		unit := strings.TrimPrefix(prefix[slices.IndexFunc(prefix, func(a string) bool { return strings.HasPrefix(a, "--unit=") })], "--unit=")
		return "/" + slice + "/" + unit, "0", nil
	}
	var mu sync.Mutex
	calls := &[]string{}
	o.ScopeExec = func(name string, args ...string) error {
		mu.Lock()
		defer mu.Unlock()
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		return nil
	}
	return o, l, calls
}

const slice = "fyr.slice/fyr-agents.slice"

// threadOf is a thread's own cgroup: the parent of the cli/ leaf Thread
// returns (V0.job-limits).
func threadOf(tr *cgroup.Tree, id string) string {
	d := tr.Thread(id)
	if d == "" {
		return ""
	}
	return filepath.Dir(d)
}

// fakeProcTicks is one process of a fake /proc with its CPU ticks (user, 100 per second), its start and its PSS.
func fakeProcTicks(t *testing.T, proc string, pid, ticks, start int, pssKB int, argv ...string) {
	t.Helper()
	write(t, filepath.Join(proc, fmt.Sprint(pid), "cmdline"), strings.Join(argv, "\x00")+"\x00")
	write(t, filepath.Join(proc, fmt.Sprint(pid), "stat"), fmt.Sprintf("%d (x) S 1 0 0 0 0 0 0 0 0 0 %d 0 0 0 0 0 1 0 %d 0 0\n", pid, ticks, start))
	write(t, filepath.Join(proc, fmt.Sprint(pid), "smaps_rollup"), fmt.Sprintf("Rss: 999 kB\nPss:   %d kB\n", pssKB))
}

// psRow is one line of `ps -A -o` TreePS: rss in KB, age and CPU in seconds.
func psRow(pid, ppid, rss, age int, cpu float64, args string) string {
	return fmt.Sprintf("%5d %5d %8d %02d:%02d %d:%05.2f S %s\n", pid, ppid, rss, age/60, age%60, int(cpu)/60, cpu-float64(int(cpu)/60*60), args)
}

func fixedPS(out *string) func() (string, error) {
	return func() (string, error) { return *out, nil }
}

var boot = time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)

type kv map[string]string

// flagged makes a detector that flags threads at t (FlagNow after a seeding
// reading and one over the memory threshold).
func flagged(t *testing.T, at time.Time, threads ...string) *learn.Detector {
	t.Helper()
	d := &learn.Detector{}
	capa := resource.Capacity{CPU: 4, Memory: 14e9}
	read := func(at time.Time, work uint64) {
		var rs []learn.Reading
		for _, th := range threads {
			rs = append(rs, learn.Reading{Thread: th, Work: work})
		}
		d.Observe(at, learn.DetectInput{Capacity: &capa, Config: learn.DefaultUndeclared, Reads: rs})
	}
	read(at.Add(-10*time.Second), 1e8)
	read(at.Add(-5*time.Second), 4e9)
	for range threads {
		if d.FlagNow(at) == "" {
			t.Fatal("nothing flagged")
		}
	}
	return d
}

func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		buf := make([]byte, 1<<20)
		t.Fatalf("%s hung:\n%s", what, buf[:runtime.Stack(buf, true)])
	}
}

const gb = 1e9

type sentSignal struct {
	pid int
	sig syscall.Signal
}

func stopGroups(out *string, kv *memKV, sent *[]sentSignal) *cgroup.ProcStops {
	return &cgroup.ProcStops{Trees: &cgroup.TreeReader{PS: fixedPS(out)}, KV: kv,
		CLIs: func() map[string]int { return map[string]int{"t_a": 10} },
		Kill: func(p int, s syscall.Signal) error { *sent = append(*sent, sentSignal{p, s}); return nil }}
}

type memKV struct {
	mu sync.Mutex
	m  map[string]string
}
type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}

func (k *memKV) GetKV(key string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[key], nil
}

func (k *memKV) SetKV(key, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[key] = v
	return nil
}

func (m kv) GetKV(k string) (string, error) { return m[k], nil }

func (m kv) SetKV(k, v string) error { m[k] = v; return nil }
