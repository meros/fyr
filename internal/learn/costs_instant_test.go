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
