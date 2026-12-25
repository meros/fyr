// The AIMD budget per resource: memory pressure cuts the memory budget, a CPU stall the CPU budget, and the resource
// that holds the head back grows on a calm host; bounded 1/N–2; every 30 s at most.
package guard

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestS4BudgetAdaptsPerResource(t *testing.T) {
	t0 := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	a := &AIMD{N: 2}
	// Under half the memory free: the slow steps (V0.queue-fast-fair).
	calm := resource.Signals{Provider: "cgroups", Slowdown: f(1.1), Headroom: f(0.4), Stall: resource.StallOK}
	if b, _ := a.Step(t0, calm, true, time.Time{}, resource.ResCPU); b != resource.Full {
		t.Fatalf("starts full: %+v", b)
	}
	b, why := a.Step(t0.Add(30*time.Second), calm, true, time.Time{}, resource.ResCPU)
	if b != (resource.Factors{CPU: 1.125, Mem: 1}) || !strings.Contains(why, "CPU budget grows") {
		t.Fatalf("CPU up: %+v %q", b, why)
	}
	b, why = a.Step(t0.Add(60*time.Second), calm, true, time.Time{}, resource.ResMem)
	if b != (resource.Factors{CPU: 1.125, Mem: 1.125}) || !strings.Contains(why, "memory budget grows") {
		t.Fatalf("memory up: %+v %q", b, why)
	}
	if b, _ := a.Step(t0.Add(70*time.Second), calm, true, time.Time{}, resource.ResCPU); b.CPU != 1.125 {
		t.Fatalf("stepped within 30 s: %+v", b)
	}
	if b, _ := a.Step(t0.Add(90*time.Second), calm, true, t0.Add(80*time.Second), resource.ResCPU); b.CPU != 1.125 {
		t.Fatalf("up although a job was admitted within 60 s: %+v", b)
	}
	if b, _ := a.Step(t0.Add(120*time.Second), calm, false, time.Time{}, resource.ResCPU); b.CPU != 1.125 {
		t.Fatalf("up with nobody waiting: %+v", b)
	}
	for i := 0; i < 20; i++ {
		b, _ = a.Step(t0.Add(time.Duration(150+30*i)*time.Second), calm, true, time.Time{}, resource.ResCPU)
	}
	if b.CPU != 2 || b.Mem != 1.125 {
		t.Fatalf("not capped at 2: %+v", b)
	}
	// A CPU stall for 60 s cuts the CPU budget only.
	slow := resource.Signals{Provider: "cgroups", Slowdown: f(3.5), Headroom: f(0.5), Stall: resource.StallOK}
	t1 := t0.Add(time.Hour)
	a.Step(t1, slow, true, time.Time{}, resource.ResCPU)
	if b, _ := a.Step(t1.Add(30*time.Second), slow, true, time.Time{}, resource.ResCPU); b.CPU != 2 {
		t.Fatalf("cut before 60 s: %+v", b)
	}
	b, why = a.Step(t1.Add(60*time.Second), slow, true, time.Time{}, resource.ResCPU)
	if b != (resource.Factors{CPU: 1.5, Mem: 1.125}) || !strings.Contains(why, "3.5×") {
		t.Fatalf("CPU cut: %+v %q", b, why)
	}
	// Memory short cuts the memory budget only, never under 1/N.
	short := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.05), Stall: resource.StallOK}
	for i := 0; i < 10; i++ {
		b, why = a.Step(t1.Add(time.Duration(120+30*i)*time.Second), short, true, time.Time{}, resource.ResCPU)
	}
	if b.Mem != 0.5 || b.CPU != 1.5 || !strings.Contains(why, "memory budget shrinks") {
		t.Fatalf("memory cut: %+v %q", b, why)
	}
	if b, _ := (&AIMD{N: 2}).Step(t0, resource.Signals{}, true, time.Time{}, ""); b != resource.Full {
		t.Fatalf("no provider: %+v", b)
	}
}

// the host stalling while the agents do not holds the budget
// where it is; the agents' own stall cuts it; without that reading the host's counts.
func TestMemoryBudgetFollowsTheAgentsOwnStall(t *testing.T) {
	t0 := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	step := func(s resource.Signals) resource.Factors {
		a := &AIMD{N: 2}
		a.Step(t0, s, true, time.Time{}, resource.ResMem)
		b, _ := a.Step(t0.Add(30*time.Second), s, true, time.Time{}, resource.ResMem)
		return b
	}
	base := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.8), Stall: resource.StallCritical}
	host := base
	host.AgentsStall = resource.StallOK
	if b := step(host); b != resource.Full {
		t.Fatalf("the host's stall moved the budget: %+v", b)
	}
	own := base
	own.AgentsStall = resource.StallCritical
	if b := step(own); b.Mem != 0.75 {
		t.Fatalf("the agents' stall did not cut: %+v", b)
	}
	if b := step(base); b.Mem != 0.75 {
		t.Fatalf("without the agents' reading the host's stall counts: %+v", b)
	}
}

// the controller reads the host's reserve, not the
// default: 15 % free is short where the host keeps 20 %.
func TestAdmissionTidyAIMDReadsTheConfiguredReserve(t *testing.T) {
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	a := &AIMD{N: 2, Policy: resource.Policy{SlowdownMax: 1.5, MemoryReserve: 0.2}}
	s := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.15), Stall: resource.StallOK}
	a.Step(t0, s, false, time.Time{}, "")
	if b, _ := a.Step(t0.Add(30*time.Second), s, false, time.Time{}, ""); b.Mem >= 1 {
		t.Fatalf("15 %% free under a 20 %% reserve did not cut: %+v", b)
	}
}
