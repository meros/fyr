package guard

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

func calmHost(disk float64) resource.Signals {
	h, s := 0.75, 1.0
	return resource.Signals{Provider: "cgroups", CPU: 8, Memory: 18e9, Headroom: &h, Slowdown: &s, Stall: resource.StallOK, AgentsStall: resource.StallOK, DeskDisk: &disk}
}

// A job that waits on a calm, roomy host is held back by the budget alone: it
// reaches the ceiling within a minute and a half, not in ten (V0.queue-fast-fair).
func TestBudgetGrowsFastOnACalmHost(t *testing.T) {
	t.Parallel()
	steps := func(disk float64, sinceGrant time.Duration) float64 {
		a, now := &AIMD{N: 2}, time.Unix(1000, 0)
		a.Step(now, calmHost(disk), true, time.Time{}, resource.ResMem)
		for range 9 {
			now = now.Add(10 * time.Second)
			a.Step(now, calmHost(disk), true, now.Add(-sinceGrant), resource.ResMem)
		}
		return a.f.Mem
	}
	if got := steps(0, time.Hour); got != AIMDMax {
		t.Fatalf("after 90 s the memory budget is %v, want %v", got, AIMDMax)
	}
	if got := steps(0, 10*time.Second); got != 1 {
		t.Fatalf("a job was admitted 10 s ago and has not shown its load, but the budget grew to %v", got)
	}
	if got := steps(40, time.Hour); got != 1 {
		t.Fatalf("the disk is busy, which leaves the CPU idle, and the budget grew to %v", got)
	}
}

func TestABusyDiskHoldsTheSecondJobOnly(t *testing.T) {
	t.Parallel()
	big, cheap := resource.Need{CPU: 2, Mem: 3e9}, resource.Need{CPU: 0.5, Mem: 1e8}
	held := []resource.Need{{CPU: 1, Mem: 1e9}}
	p := resource.DefaultPolicy
	if ok, why, bind := Decide(p, calmHost(30), resource.Full, 2, held, big); ok || bind != resource.ResDisk || !strings.Contains(why, "disk") {
		t.Fatalf("beside a running job: %v %q %q", ok, why, bind)
	}
	if ok, why, _ := Decide(p, calmHost(30), resource.Full, 2, nil, big); !ok {
		t.Fatalf("one job always runs: %s", why)
	}
	if ok, why, _ := Decide(p, calmHost(30), resource.Full, 2, held, cheap); !ok {
		t.Fatalf("a cheap job: %s", why)
	}
	none := calmHost(0)
	none.DeskDisk = nil
	if ok, why, _ := Decide(p, none, resource.Full, 2, held, big); !ok {
		t.Fatalf("a host that cannot read it: %s", why)
	}
}
