// V0.admission-tidy: without a CPU stall reading a job's demand is what it got
// times the run's mean slowdown (decision 0029 section 0 (d)); the job's
// baseline is taken at the gate's grant, not at the next tick; the headroom
// subtracts only the page cache that is not being read back.
package jobs

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// V0.admission-tidy (2): one core got over 100 s on a host that ran new jobs
// 2× slow wanted about two; a factor over 3 learns at half weight.
func TestAdmissionTidyDemandWithoutAStallReadingUsesTheSlowdown(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	h := &hold{kind: resource.Test, since: t0, last: t0.Add(100 * time.Second), cpu: 100_000_000, sSum: 4, sN: 2}
	r, ok := (&Jobs{}).record("t_a", h)
	if !ok || r.Cores != 1 || r.Demand != 2 {
		t.Fatalf("%+v", r)
	}
	h = &hold{kind: resource.Test, since: t0, last: t0.Add(100 * time.Second), cpu: 100_000_000, sSum: 9, sN: 1}
	if r, _ := (&Jobs{}).record("t_a", h); r.Demand != demandMax {
		t.Fatalf("not capped at 4×: %+v", r)
	}
	h = &hold{kind: resource.Test, since: t0, last: t0.Add(100 * time.Second), cpu: 100_000_000}
	if r, _ := (&Jobs{}).record("t_a", h); r.Demand != 1 {
		t.Fatalf("without a slowdown: %+v", r)
	}
}

// V0.admission-tidy (3): the tracker made the hold at the first tick after the
// grant (up to 5 s late), so the job's first seconds went into its baseline. A
// mark at the gate is the baseline.
func TestAdmissionTidyTheBaselineIsTakenAtTheGrant(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	now := t0
	p := slots.New(2)
	p.Now = func() time.Time { return now }
	j := &Jobs{Now: func() time.Time { return now }}
	p.Acquire("t_a", resource.Test)
	j.Mark("t_a", cgroup.Reading{CPU: 0, HasCPU: true, Mem: 1 << 30}, nil, t0)
	read := func(cpu uint64, mem uint64) map[string]cgroup.Reading {
		return map[string]cgroup.Reading{"t_a": {CPU: cpu, HasCPU: true, Mem: mem}}
	}
	now = t0.Add(4 * time.Second) // 2 cores since the grant, 2 GB more
	j.Tick(nil, read(8_000_000, 3<<30), p.Snapshot(), nil, nil, now)
	now = t0.Add(9 * time.Second)
	j.Tick(nil, read(18_000_000, 3<<30), p.Snapshot(), nil, nil, now)
	p.Release("t_a")
	now = t0.Add(14 * time.Second)
	j.Tick(nil, nil, p.Snapshot(), nil, nil, now)
	rs := j.Records()
	if len(rs) != 1 || rs[0].Cores != 2 || rs[0].Peak != 2<<30 {
		t.Fatalf("%+v", rs)
	}
	// A mark from an earlier grant is not this hold's baseline.
	j.Mark("t_a", cgroup.Reading{CPU: 0, HasCPU: true}, nil, t0)
	now = t0.Add(10 * time.Minute)
	p.Acquire("t_a", resource.Test)
	j.Tick(nil, read(30_000_000, 1<<30), p.Snapshot(), nil, nil, now)
	now = now.Add(5 * time.Second)
	j.Tick(nil, read(35_000_000, 1<<30), p.Snapshot(), nil, nil, now)
	p.Release("t_a")
	j.Tick(nil, nil, p.Snapshot(), nil, nil, now.Add(5*time.Second))
	if rs := j.Records(); len(rs) != 2 || rs[1].Cores != 1 {
		t.Fatalf("a stale mark was used: %+v", rs)
	}
}
