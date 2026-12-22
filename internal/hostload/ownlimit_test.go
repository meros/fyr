// V0.guard-own-limits: a stall that a cgroup of the agents makes at its own
// memory.high (a job's limit, a thread's budget) is not the agents' stall;
// the slice at its own memory.high, another cgroup's stall and the unit near
// oomd's limit still are.
package hostload

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
)

// ownLimitHost is a fake tree: thread t1 runs a 5.7 GB job held at its
// limit, thread t2 is busy beside it; the agents' slice reads 18 % full
// (the 21 Dec 18:20 reading). It returns the sampler, the agents' dir and a
// clock to move.
func ownLimitHost(t *testing.T) (*Sampler, string, *time.Time) {
	t.Helper()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   20000000 kB\n")
	write(t, filepath.Join(proc, "pressure", "memory"), memPSI(0.5))
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(uint64(6)<<30))
	write(t, filepath.Join(agents, "memory.pressure"), memPSI(18))
	write(t, filepath.Join(agents, "memory.events.local"), "low 0\nhigh 0\nmax 0\noom 0\n")
	job := filepath.Join(agents, "t1", "job")
	write(t, filepath.Join(agents, "t1", "memory.high"), fmt.Sprint(uint64(9)<<30))
	write(t, filepath.Join(agents, "t1", "memory.events.local"), "high 0\n")
	write(t, filepath.Join(agents, "t1", "memory.pressure"), memPSI(18))
	write(t, filepath.Join(job, "memory.high"), fmt.Sprint(uint64(5700)<<20))
	write(t, filepath.Join(job, "memory.current"), fmt.Sprint(uint64(5690)<<20))
	write(t, filepath.Join(job, "memory.events.local"), "high 100\n")
	write(t, filepath.Join(job, "memory.pressure"), memPSI(20))
	write(t, filepath.Join(agents, "t2", "memory.high"), "max\n")
	write(t, filepath.Join(agents, "t2", "memory.events.local"), "high 0\n")
	write(t, filepath.Join(agents, "t2", "memory.pressure"), memPSI(0.3))
	now := time.Date(2026, 12, 21, 18, 20, 0, 0, time.UTC)
	s := &Sampler{Tree: tr, Proc: proc, Cores: 8, Now: func() time.Time { return now }}
	return s, agents, &now
}

func TestOwnLimitsAJobHeldAtItsLimitIsNotTheAgentsStall(t *testing.T) {
	t.Parallel()
	s, agents, now := ownLimitHost(t)
	job := filepath.Join(agents, "t1", "job")
	// First sight: it sits at its limit and has hit it.
	l := s.Get()
	if l.AgentsMemoryStall != "ok" || l.AgentsOwnLimits == nil || fmt.Sprint(l.AgentsOwnLimits.Held) != "[t1/job]" {
		t.Fatalf("first read: stall %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
	// It keeps hitting it.
	*now = now.Add(5 * time.Second)
	write(t, filepath.Join(job, "memory.events.local"), "high 149\n")
	l = s.Get()
	if l.AgentsMemoryStall != "ok" || l.AgentsOwnLimits == nil || l.AgentsOwnLimits.Full != 18 {
		t.Fatalf("held: stall %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
	sig := s.Signals()
	if crit, _ := sig.Critical(); crit || sig.AgentsStall != resource.StallOK || sig.OwnLimits != "t1/job" {
		t.Fatalf("signals: %+v", sig)
	}
	// The PSI trigger on the slice fires on the same stall: not critical.
	s.Triggered()
	if sig := s.Signals(); sig.Triggered || sig.AgentsStall != resource.StallOK {
		t.Fatalf("a trigger on a stall at its own limit: %+v", sig)
	}
	// The events stop rising: OwnLimitWindow later the slice's reading counts again.
	*now = now.Add(OwnLimitWindow)
	l = s.Get()
	if l.AgentsMemoryStall != "critical" || l.AgentsOwnLimits != nil {
		t.Fatalf("after the window: stall %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
}

func TestOwnLimitsAThreadHeldAtItsBudgetIsNotTheAgentsStall(t *testing.T) {
	t.Parallel()
	s, agents, now := ownLimitHost(t)
	write(t, filepath.Join(agents, "t1", "job", "memory.events.local"), "high 0\n")
	write(t, filepath.Join(agents, "t1", "job", "memory.current"), "0\n")
	s.Get()
	*now = now.Add(5 * time.Second)
	write(t, filepath.Join(agents, "t1", "memory.events.local"), "high 40\n")
	l := s.Get()
	if l.AgentsMemoryStall != "ok" || l.AgentsOwnLimits == nil || fmt.Sprint(l.AgentsOwnLimits.Held) != "[t1]" {
		t.Fatalf("a thread at its budget: stall %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
}

func TestOwnLimitsAnotherCgroupsStallStillCounts(t *testing.T) {
	t.Parallel()
	s, agents, now := ownLimitHost(t)
	s.Get()
	*now = now.Add(5 * time.Second)
	write(t, filepath.Join(agents, "t1", "job", "memory.events.local"), "high 149\n")
	// t2 has no limit and stalls too: the shortage is real.
	write(t, filepath.Join(agents, "t2", "memory.pressure"), memPSI(12))
	if l := s.Get(); l.AgentsMemoryStall != "critical" {
		t.Fatalf("another thread stalls: %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
	// Its avg10 lags; the rate of its total since the last read counts: 1 s of
	// full stall in 5 s is 20 %.
	*now = now.Add(5 * time.Second)
	write(t, filepath.Join(agents, "t1", "job", "memory.events.local"), "high 199\n")
	write(t, filepath.Join(agents, "t2", "memory.pressure"), "some avg10=1.00 avg60=0.00 avg300=0.00 total=1000001\nfull avg10=1.00 avg60=0.00 avg300=0.00 total=1000001\n")
	if l := s.Get(); l.AgentsMemoryStall != "critical" || l.AgentsOwnLimits.Others < 10 {
		t.Fatalf("by its total: %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
}

func TestOwnLimitsTheSliceAtItsOwnLimitIsAShortage(t *testing.T) {
	t.Parallel()
	s, agents, now := ownLimitHost(t)
	s.Get()
	*now = now.Add(5 * time.Second)
	write(t, filepath.Join(agents, "t1", "job", "memory.events.local"), "high 149\n")
	write(t, filepath.Join(agents, "memory.events.local"), "low 0\nhigh 7\nmax 0\noom 0\n")
	if l := s.Get(); l.AgentsMemoryStall != "critical" || l.AgentsOwnLimits != nil {
		t.Fatalf("the agents at their budget: %q own %+v", l.AgentsMemoryStall, l.AgentsOwnLimits)
	}
}

func TestOwnLimitsKeepNearOomd(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 18, 20, 0, 0, time.UTC)
	h, unitFull := 0.64, 80.0
	s := &Sampler{Now: func() time.Time { return now }}
	s.pub.Store(&Load{Provider: "cgroups", Headroom: &h, MemoryStall: "ok", AgentsMemoryStall: "ok",
		AgentsOwnLimits: &OwnLimits{Full: 80, Held: []string{"t1/job"}}, UnitMemoryStall: &unitFull, OomdLimit: 85})
	sig := s.Signals()
	if !sig.NearOomd() || sig.OomdWhy() == "" {
		t.Fatalf("a stall at its own limit near oomd's limit: %+v", sig)
	}
}

func TestOwnLimitsHeldNames(t *testing.T) {
	t.Parallel()
	o := &OwnLimits{Held: []string{"fyr-agent-t_b343.2.scope/job", "t_a", "t_b/undeclared", "t_c"}}
	if got := o.HeldNames(); got != "t_b343/job,t_a,t_b/undeclared,+1" {
		t.Fatalf("HeldNames %q", got)
	}
	if (*OwnLimits)(nil).HeldNames() != "" {
		t.Fatal("nil")
	}
}

func TestOwnLimitsUnderTheRoomTheStallCounts(t *testing.T) {
	t.Parallel()
	s, agents, now := ownLimitHost(t)
	s.Get()
	*now = now.Add(5 * time.Second)
	write(t, filepath.Join(agents, "t1", "job", "memory.events.local"), "high 149\n")
	// 11 of the 13 GB in use: the limits share out a budget that is short.
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(uint64(11)<<30))
	if l := s.Get(); l.AgentsMemoryStall != "critical" || l.AgentsOwnLimits != nil {
		t.Fatalf("under OwnLimitRoom: %q own %+v headroom %v", l.AgentsMemoryStall, l.AgentsOwnLimits, *l.Headroom)
	}
}
