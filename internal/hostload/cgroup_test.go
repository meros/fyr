// SPEC 0.5 V0.80: the unit splits into server/ and agents/, each thread runs in agents/<id>/, and Fyr runs as
// before without a delegated cgroup. The cgroupfs here is a plain directory.
package hostload

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
)

func TestV080LoadSample(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "10.50 6.00 4.25 3/900 1234\n")
	write(t, filepath.Join(proc, "pressure", "cpu"), "some avg10=42.50 avg60=30.00 avg300=12.00 total=1\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n")
	agents := filepath.Join(o.FS, unit, "agents")
	td := threadOf(tr, "t_busy")
	stat := func(p string, usec int) {
		write(t, filepath.Join(p, "cpu.stat"), fmt.Sprintf("usage_usec %d\nuser_usec 1\nsystem_usec 1\n", usec))
	}
	stat(agents, 10_000_000)
	stat(td, 4_000_000)
	write(t, filepath.Join(agents, "memory.current"), "3000000000\n")
	write(t, filepath.Join(td, "memory.current"), "1000000000\n")
	now := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	s := &Sampler{Tree: tr, Proc: proc, Cores: 8, Now: func() time.Time { return now }}

	l := s.Get()
	if l.Cores != 8 || l.Load != [3]float64{10.5, 6, 4.25} || l.CPUPressure == nil || *l.CPUPressure != 42.5 || !l.Cgroups {
		t.Fatalf("machine %+v", l)
	}
	if l.Agents == nil || l.Agents.CPU != nil || l.Agents.CPUMax != 4 || l.Agents.Memory != 3_000_000_000 || l.Agents.MemoryMax != 14<<30 {
		t.Fatalf("agents on the first read %+v", l.Agents)
	}
	if len(l.Threads) != 1 || l.Threads[0].ID != "t_busy" || l.Threads[0].CPU != nil || l.Threads[0].Memory != 1_000_000_000 {
		t.Fatalf("threads on the first read %+v", l.Threads)
	}

	// A second ask within 2 s reads nothing new.
	stat(td, 9_000_000)
	now = now.Add(time.Second)
	if l2 := s.Get(); l2.Threads[0].CPU != nil {
		t.Fatal("read again within 2 s")
	}
	now = now.Add(time.Second) // 2 s after the first read: 5 s of CPU → 2.5 cores
	stat(agents, 16_000_000)
	l = s.Get()
	if c := l.Threads[0].CPU; c == nil || *c != 2.5 {
		t.Fatalf("thread cpu %v", c)
	}
	if c := l.Agents.CPU; c == nil || *c != 3 {
		t.Fatalf("agents cpu %v", c)
	}
}

func TestV080LoadWithoutCgroups(t *testing.T) {
	t.Parallel()
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 2.00 3.00 1/10 1\n")
	s := &Sampler{Proc: proc, Cores: 4}
	l := s.Get()
	if l.Cgroups || l.Agents != nil || l.Threads == nil || len(l.Threads) != 0 || l.CPUPressure != nil || l.Load[2] != 3 {
		t.Fatalf("%+v", l)
	}
}
