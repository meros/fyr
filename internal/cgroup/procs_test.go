package cgroup

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeProcTicks is one process of a fake /proc with its CPU ticks (user, 100 per second), its start and its PSS.
func fakeProcTicks(t *testing.T, proc string, pid, ticks, start int, pssKB int, argv ...string) {
	t.Helper()
	write(t, filepath.Join(proc, fmt.Sprint(pid), "cmdline"), strings.Join(argv, "\x00")+"\x00")
	write(t, filepath.Join(proc, fmt.Sprint(pid), "stat"), fmt.Sprintf("%d (x) S 1 0 0 0 0 0 0 0 0 0 %d 0 0 0 0 0 1 0 %d 0 0\n", pid, ticks, start))
	write(t, filepath.Join(proc, fmt.Sprint(pid), "smaps_rollup"), fmt.Sprintf("Rss: 999 kB\nPss:   %d kB\n", pssKB))
}

// V0.thread-load-header: the breakdown lists the processes of the thread's cgroup and its child cgroups, one row per
// command and leaf, with the cores each used between two reads and the memory each holds.
func TestThreadLoadHeaderProcs(t *testing.T) {
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	proc := t.TempDir()
	fakeProcTicks(t, proc, 10, 100, 1, 500*1024, "claude", "--output-format", "stream-json")
	fakeProcTicks(t, proc, 21, 1000, 2, 2*1024*1024, "go", "test", "./...")
	fakeProcTicks(t, proc, 22, 500, 3, 1024*1024, "go", "test", "./...")
	write(t, filepath.Join(td, CLIDir, "cgroup.procs"), "10\n")
	write(t, filepath.Join(td, jobDir, "cgroup.procs"), "21\n22\n")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	defer func(g time.Duration) { ProcGap = g }(ProcGap)
	ProcGap = time.Millisecond
	s := &Sampler{Tree: tr, Proc: proc, Cores: 8, Now: func() time.Time { return now }}

	first := s.Procs("t_a")
	if !first.Supported || len(first.Procs) != 2 {
		t.Fatalf("first read %+v", first)
	}
	// Five seconds later the job used 20 s of CPU over its two processes, the CLI 0.5 s.
	now = now.Add(5 * time.Second)
	fakeProcTicks(t, proc, 10, 150, 1, 500*1024, "claude", "--output-format", "stream-json")
	fakeProcTicks(t, proc, 21, 2500, 2, 2*1024*1024, "go", "test", "./...")
	fakeProcTicks(t, proc, 22, 1000, 3, 1024*1024, "go", "test", "./...")
	got := s.Procs("t_a")
	if len(got.Procs) != 2 {
		t.Fatalf("procs %+v", got.Procs)
	}
	job, cli := got.Procs[0], got.Procs[1]
	if job.Name != "go" || job.Group != jobDir || job.Count != 2 || job.CPU == nil || *job.CPU != 4 || job.Memory != 3<<30 {
		t.Fatalf("job row %+v cpu %v", job, job.CPU)
	}
	if cli.Name != "claude" || cli.Group != CLIDir || cli.CPU == nil || *cli.CPU != 0.1 || cli.Memory != 500<<20 {
		t.Fatalf("cli row %+v cpu %v", cli, cli.CPU)
	}
	// A reused pid (another start time) is not compared with the process before it.
	now = now.Add(5 * time.Second)
	fakeProcTicks(t, proc, 10, 90000, 7, 500*1024, "claude")
	if c := s.Procs("t_a").Procs; c[len(c)-1].CPU == nil || *c[len(c)-1].CPU != 0 {
		t.Fatalf("a reused pid %+v", c[len(c)-1])
	}
}

// Without the cgroup tree there is no breakdown, and the reply says so.
func TestThreadLoadHeaderProcsWithoutCgroups(t *testing.T) {
	if p := (&Sampler{Proc: t.TempDir()}).Procs("t_a"); p.Supported || len(p.Procs) != 0 {
		t.Fatalf("%+v", p)
	}
}

// V0.thread-load-header: the history keeps one point per HistoryEvery (the mean CPU of its reads, the last memory),
// at most HistoryKeep of them, and forgets a thread no longer read.
func TestThreadLoadHeaderHistory(t *testing.T) {
	var h loadHistory
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	f := func(v float64) *float64 { return &v }
	// Three reads 5 s apart close the first point at 15 s.
	h.add([]ThreadLoad{{ID: "t_a", CPU: f(1), Memory: 10}}, at)
	h.add([]ThreadLoad{{ID: "t_a", CPU: f(2), Memory: 20}}, at.Add(5*time.Second))
	h.add([]ThreadLoad{{ID: "t_a", CPU: f(3), Memory: 30}}, at.Add(10*time.Second))
	if p := h.of("t_a"); len(p) != 0 {
		t.Fatalf("closed early %+v", p)
	}
	h.add([]ThreadLoad{{ID: "t_a", Memory: 40}}, at.Add(15*time.Second))
	p := h.of("t_a")
	if len(p) != 1 || p[0].CPU == nil || *p[0].CPU != 2 || p[0].Memory != 40 {
		t.Fatalf("first point %+v", p)
	}
	for i := 4; i < 4+3*HistoryKeep*2; i++ {
		h.add([]ThreadLoad{{ID: "t_a", CPU: f(float64(i)), Memory: uint64(i)}}, at.Add(time.Duration(i)*5*time.Second))
	}
	if p := h.of("t_a"); len(p) != HistoryKeep {
		t.Fatalf("kept %d points", len(p))
	}
	// A thread not read for ten minutes is gone.
	h.add([]ThreadLoad{{ID: "t_b"}}, at.Add(time.Hour))
	if p := h.of("t_a"); p != nil {
		t.Fatalf("not forgotten %d", len(p))
	}
}
