package learn

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.admission-blips: a run that ended before the sampler read it (instant)
// teaches a near-zero cost; a long run that measured nothing still teaches
// nothing new but its wall, so the class stops being instant.
func TestInstantRunsTeachANearZeroCost(t *testing.T) {
	host := resource.Signals{CPU: 6, Memory: 31e9}
	var c Costs
	c.Learn(Run{Class: "acme: docker ps", Wall: 0.4})
	l, ok := c.Learned("acme: docker ps")
	if !ok || l.Runs != 1 || l.Demand != resource.InstantDemand || l.Peak != 0 {
		t.Fatalf("instant run: %+v %v", l, ok)
	}
	if !l.Instant(host) {
		t.Fatalf("not instant: %+v", l)
	}
	need := resource.NeedOfLearned(l, host, 2)
	if c, m := need.Shares(host); c > resource.MinShare+1e-9 || m > resource.MinShare+1e-9 {
		t.Fatalf("an instant class needs %.2f CPU, %.2f memory: want the floor, not the prior", c, m)
	}

	// A long run that measured nothing (a host that cannot measure) is no
	// cost, but the class is no longer instant.
	c.Learn(Run{Class: "acme: docker ps", Wall: 300})
	l, _ = c.Learned("acme: docker ps")
	if l.Runs != 1 || l.Instant(host) {
		t.Fatalf("after a long unmeasured run: %+v", l)
	}
	if need := resource.NeedOfLearned(l, host, 2); need != resource.Prior(host, 2) {
		t.Fatalf("not instant any more, so the prior: %+v", need)
	}

	// A long unmeasured run of a class never learned teaches nothing.
	c.Learn(Run{Class: "acme: make test", Wall: 300})
	if _, ok := c.Learned("acme: make test"); ok {
		t.Fatal("learned from nothing")
	}

	// A short run that did use the host is not instant.
	c.Learn(Run{Class: "acme: tsc", Demand: 3, Peak: 2e9, Wall: 8})
	if l, _ := c.Learned("acme: tsc"); l.Instant(host) {
		t.Fatalf("a short heavy run read as instant: %+v", l)
	}
}

// V0.instant-gate-hold: TinyMemory holds for an instant class from its first
// run, or any class with at least LearnRuns runs whose peak is at most MinShare
// of host memory; Costs.TinyMemory checks every project entry for the class.
func TestTinyMemoryAcrossProjects(t *testing.T) {
	host := resource.Signals{CPU: 6, Memory: 31e9}
	var c Costs

	// Unknown class is not tiny.
	if c.TinyMemory("acme-board move", host) {
		t.Fatal("unknown class read as tiny")
	}

	// Single instant run (29 MB, 0.01 cores, 0.7 s) proves tiny memory.
	c.Learn(Run{Class: "acme: acme-board move", Demand: 0.01, Peak: 29e6, Wall: 0.7})
	if !c.TinyMemory("acme-board move", host) {
		t.Fatal("instant 29 MB helper did not read as tiny memory")
	}

	// A class with 3 runs of 35 MB peak is tiny even if a run burst CPU > 2% or waited > 10 s on network.
	for _, w := range []float64{0.3, 2.89, 12.0} {
		c.Learn(Run{Class: "acme: local-mark review", Demand: 0.25, Peak: 35e6, Wall: w})
	}
	if !c.TinyMemory("local-mark review", host) {
		t.Fatal("3-run 35 MB helper did not read as tiny memory")
	}

	// Under LearnRuns with a non-instant run (> 10 s) does not prove tiny memory.
	c.Learn(Run{Class: "acme: slow-init", Demand: 0.2, Peak: 30e6, Wall: 15})
	if c.TinyMemory("slow-init", host) {
		t.Fatal("single non-instant run read as tiny memory")
	}

	// If another project runs the same command name heavily, the class is NOT tiny.
	c.Learn(Run{Class: "beta: acme-board move", Demand: 2.0, Peak: 3e9, Wall: 40})
	if c.TinyMemory("acme-board move", host) {
		t.Fatal("class with a 3 GB run in another project still read as tiny")
	}

	// Missing host memory returns false.
	if c.TinyMemory("local-mark review", resource.Signals{}) {
		t.Fatal("tiny without host memory")
	}
}
