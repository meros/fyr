package hostload

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
)

// The guard's wake rule reads the agents' and a thread's working set
// (memory.current less inactive_file), never page cache the kernel can drop
// at no cost (V0.guard-wake-working-set). The numbers are a host's: the agents
// held 10 GB, 5 GB of it inactive cache, 4.6 GB of that in one idle thread,
// and a frozen job of 0.9 GB could not wake under its 8.3 GB cap.
func TestGuardSignalsReadWorkingSet(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 1.00 1.00 1/100 1\n")
	agents := filepath.Join(o.FS, unit, "agents")
	idle := threadOf(tr, "t_idle")
	job := threadOf(tr, "t_job")
	write(t, filepath.Join(agents, "memory.current"), "10000000000\n")
	write(t, filepath.Join(agents, "memory.stat"), "anon 900000000\nfile 6100000000\ninactive_file 5000000000\n")
	write(t, filepath.Join(idle, "memory.current"), "4700000000\n")
	write(t, filepath.Join(idle, "memory.stat"), "anon 64000000\ninactive_file 4600000000\n")
	write(t, filepath.Join(job, "memory.current"), "1000000000\n")
	write(t, filepath.Join(job, "memory.stat"), "anon 900000000\ninactive_file 100000000\n")
	now := time.Date(2026, 12, 23, 16, 43, 56, 0, time.UTC)
	s := &Sampler{Tree: tr, Proc: proc, Cores: 8, Now: func() time.Time { return now }}

	l := s.Get()
	if l.Agents == nil || l.Agents.Memory != 10_000_000_000 {
		t.Fatalf("agents' memory stays the raw reading: %+v", l.Agents)
	}
	if got := s.Signals().AgentsMem; got != 5_000_000_000 {
		t.Fatalf("AgentsMem = %d, want the working set 5000000000", got)
	}
	if got := s.ThreadMemory("t_idle"); got != 100_000_000 {
		t.Fatalf("ThreadMemory(idle) = %d, want its working set 100000000", got)
	}
	if got := s.ThreadMemory("t_job"); got != 900_000_000 {
		t.Fatalf("ThreadMemory(job) = %d, want its working set 900000000", got)
	}
}
