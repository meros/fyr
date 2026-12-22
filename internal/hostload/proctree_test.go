package hostload

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/jobs"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/slots"
)

// The numbers of a Mac: a held job is measured from the tree under the CLI,
// reads as running, and its class learns what it used.
func TestV207AHeldJobIsMeasuredFromTheProcessTree(t *testing.T) {
	t.Parallel()
	now := time.Now() // the pool stamps a grant with the clock
	out := psRow(10, 1, 100000, 600, 1, "claude")
	p := slots.New(2)
	j := &jobs.Jobs{}
	s := &Sampler{Proc: t.TempDir(), Cores: 8, Slots: p, Jobs: j, Trees: &cgroup.TreeReader{PS: fixedPS(&out)},
		CLIs: func() map[string]int { return map[string]int{"t_a": 10} }, Now: func() time.Time { return now }}
	s.Tick()
	p.Acquire("t_a", resource.Test)
	j.Saw("t_a", "make test")
	now = now.Add(5 * time.Second)
	s.Tick()
	for i := 1; i <= 12; i++ { // a minute at two cores, 1 GB over the CLI
		now = now.Add(5 * time.Second)
		out = psRow(10, 1, 100000, 600, 1, "claude") + psRow(20, 10, 1<<20, 5*i, float64(10*i), "make test")
		s.Tick()
	}
	l := s.Get()
	if len(l.Threads) != 1 || l.Threads[0].ID != "t_a" || l.Threads[0].CPU == nil || *l.Threads[0].CPU != 2 || l.Agents == nil || l.Agents.Memory == 0 || l.Cgroups {
		t.Fatalf("the load shows the thread: %+v %+v", l.Threads, l.Agents)
	}
	if at, ok := j.Active("t_a"); !ok || !at.Equal(now.UTC()) {
		t.Fatalf("a running job reads as idle: %v", at)
	}
	if c, grew, ok := j.LiveUse("t_a"); !ok || c < 1.5 || grew != 1<<30 {
		t.Fatalf("live use %v %d %v", c, grew, ok)
	}
	if u, ok := s.TreeCPUTime("t_a"); !ok || u != 120*time.Second {
		t.Fatalf("cpu time %v %v", u, ok)
	}
	p.Release("t_a")
	now = now.Add(5 * time.Second)
	s.Tick()
	rs := j.Records()
	if len(rs) != 1 || rs[0].Cores < 1.5 || rs[0].Peak != 1<<30 {
		t.Fatalf("%+v", rs)
	}
	if l, ok := j.Learned("make test"); !ok || l.Demand < 1.5 || l.Peak != 1<<30 {
		t.Fatalf("learned %+v %v", l, ok)
	}
}

func TestV207BUndeclaredWorkIsNamedFromTheProcessTree(t *testing.T) {
	t.Parallel()
	now := boot.Add(time.Hour)
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal: 16000000 kB\nMemAvailable: 12000000 kB\n")
	cli := psRow(10, 1, 100000, 3600, 1, "claude") + psRow(11, 10, 90000, 3500, 1, "node mcp.js")
	out := cli
	g := &cgroup.JobGroups{}
	g.Bash("t_a", "cd web && yarn pre-push:check")
	s := &Sampler{Proc: proc, Cores: 8, Groups: g, Detect: &learn.Detector{}, Trees: &cgroup.TreeReader{PS: fixedPS(&out)},
		CLIs: func() map[string]int { return map[string]int{"t_a": 10} }, Now: func() time.Time { return now },
		Project: func(string) string { return "Fyr" }}
	for i := 0; i < 4; i++ {
		s.Tick()
		now = now.Add(5 * time.Second)
	}
	wrapper := "/bin/zsh -c source /Users/u/.claude/shell-snapshots/snapshot-zsh-1.sh && eval 'cd web && yarn pre-push:check'"
	for i := 1; i <= 20; i++ {
		out = cli + psRow(20, 10, 4000, 5*i, 0, wrapper) + psRow(21, 20, 3<<20, 5*i, float64(20*i), "node check.js")
		s.Tick()
		now = now.Add(5 * time.Second)
	}
	fl := s.Detect.Flags()
	if len(fl) != 1 || fl[0].Command != "cd web && yarn pre-push:check" {
		t.Fatalf("%+v", fl)
	}
	if u := s.Undeclared(); len(u) != 1 || u[0].Name != "Fyr" {
		t.Fatalf("%+v", u)
	}
	// When no project or title is known, nameOf returns a human-readable fallback rather than the raw thread id.
	s.names.Store(nil)
	if got := s.nameOf("t_82fb1ecbe4ce10e2"); got != "another thread" {
		t.Fatalf("nameOf without name = %q, want %q", got, "another thread")
	}
	if r := s.Roots(fl[0]); len(r) != 1 || r[0].PID != 20 || r[0].RSS != (4000+3<<20)*1024 {
		t.Fatalf("roots %+v", r)
	}
}
