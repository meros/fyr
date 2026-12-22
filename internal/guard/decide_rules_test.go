// Decide by the rules: admission by a budget of costs, gated by the slowdown and memory; one job always runs; a host
// without a provider keeps the fixed count. Why names the resource that holds the head back.
package guard

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestS2DecideByTheRules(t *testing.T) {
	// V0.163: a host of 4 cores and 8 GiB; the prior (1/N of N 2) is 2 cores and 4 GiB.
	p := resource.Policy{SlowdownMax: 1.5, MemoryReserve: 0.10}
	host := func(slow, free float64, st resource.Stall) resource.Signals {
		return resource.Signals{Provider: "cgroups", Slowdown: f(slow), Headroom: f(free), Stall: st, CPU: 4, Memory: 8 * gb}
	}
	job := resource.Need{CPU: 2, Mem: 2 * gb}
	idle := resource.Need{CPU: 0.2, Mem: gb / 2}
	cheap := resource.Need{CPU: 0.4, Mem: gb / 2}
	for _, c := range []struct {
		name string
		sig  resource.Signals
		held []resource.Need
		head resource.Need
		ok   bool
		why  string
	}{
		{"fits", host(1.1, 0.6, resource.StallOK), []resource.Need{job}, job, true, ""},
		{"over the CPU budget", host(1.1, 0.6, resource.StallOK), []resource.Need{job, job}, job, false, "needs ≈ 50 % CPU, 0 % free"},
		{"an idle hold leaves room", host(1.1, 0.6, resource.StallOK), []resource.Need{job, idle}, resource.Need{CPU: 1.5, Mem: gb}, true, ""},
		{"slow CPU holds a normal job", host(2.1, 0.6, resource.StallOK), []resource.Need{job}, job, false, "new jobs run 2.1× slower"},
		{"slow CPU lets a cheap job in", host(2.1, 0.6, resource.StallOK), []resource.Need{job}, cheap, true, ""},
		{"progress: nothing runs, slow CPU", host(5, 0.6, resource.StallOK), nil, job, true, ""},
		{"memory short holds even with nothing running", host(1, 0.06, resource.StallOK), nil, job, false, "memory: 6 % free"},
		{"an elevated stall alone holds nothing (cache reclaim at memory.high)", host(1, 0.6, resource.StallElevated), nil, job, true, ""},
		{"a critical stall holds", host(1, 0.6, resource.StallCritical), nil, job, false, "memory stalls (critical)"},
		// V0.guard-agents-stall: the agents' own stall, with the host's fine.
		{"the agents' critical stall holds", resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.6), Stall: resource.StallOK, AgentsStall: resource.StallCritical, CPU: 4, Memory: 8 * gb}, nil, job, false, "the agents' memory stalls (critical)"},
		{"near oomd's limit holds", resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.6), Stall: resource.StallOK, UnitStall: f(55), OomdLimit: 60, CPU: 4, Memory: 8 * gb}, nil, job, false, "memory stalls near oomd's limit (55 % of 60 %)"},
		{"no provider: the fixed count", resource.Signals{}, []resource.Need{job}, job, true, ""},
		{"no provider: full", resource.Signals{}, []resource.Need{idle, idle}, job, false, "2 of 2 heavy jobs run"},
		{"no slowdown yet: budget and memory only", resource.Signals{Provider: "proc", Headroom: f(0.6), CPU: 4, Memory: 8 * gb}, []resource.Need{job}, job, true, ""},
	} {
		ok, why, _ := Decide(p, c.sig, resource.Full, 2, c.held, c.head)
		if ok != c.ok || !strings.Contains(why, c.why) || (c.ok && why != "") {
			t.Errorf("%s: got %v %q, want %v %q", c.name, ok, why, c.ok, c.why)
		}
	}
}

func TestV163WhyNamesTheResource(t *testing.T) {
	_, why, res := Decide(resource.DefaultPolicy, host6, resource.Full, 2, []resource.Need{{CPU: 4, Mem: gb}}, resource.Need{CPU: 2.7, Mem: gb})
	if why != "needs ≈ 45 % CPU, 33 % free" || res != resource.ResCPU {
		t.Fatalf("%q %q", why, res)
	}
	_, why, _ = Decide(resource.DefaultPolicy, resource.Signals{}, resource.Full, 2, []resource.Need{{}, {}}, resource.Need{})
	if !strings.Contains(why, "2 of 2 heavy jobs run") {
		t.Fatalf("counted %q", why)
	}
}
