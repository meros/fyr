package learn

import (
	"slices"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.short-class: a class that learned another job's wall and memory from its
// thread's hold is healed by its own runs, without the owner's reset, and is
// short once they say so.
func TestOwnRunsHealAPollutedClass(t *testing.T) {
	var c Costs
	c.Put("acme: post-status", resource.Learned{Demand: 4.1, Peak: 2 << 30, Walls: []float64{11, 461, 860, 15}, Runs: 67})
	for i := range resource.OwnRuns {
		if l, _ := c.Learned("acme: post-status"); l.Short() {
			t.Fatalf("short after %d own runs", i)
		}
		c.Learn(Run{Class: "acme: post-status", Demand: 0.1, Cores: 0.1, Peak: 30 << 20, Wall: 2, Own: true})
	}
	l, _ := c.Learned("acme: post-status")
	if l.Demand != 0.1 || l.Peak != 30<<20 || !slices.Equal(l.Walls, []float64{2, 2, 2, 2, 2}) || l.OwnWalls != nil {
		t.Fatalf("not healed: %+v", l)
	}
	if !l.Short() || !l.Instant(resource.Signals{CPU: 8, Memory: 24 << 30}) {
		t.Fatalf("a 2 s class is not short and instant: %+v", l)
	}

	// Beside another job its use is only a bound: it never raises the class.
	c.Learn(Run{Class: "acme: post-status", Demand: 5, Cores: 5, Peak: 6 << 30, Wall: 3, Shared: true})
	if l, _ := c.Learned("acme: post-status"); l.Demand > 0.1 || l.Peak > 30<<20 {
		t.Fatalf("a shared run raised the class: %+v", l)
	}
	// Its own larger run does, at once.
	c.Learn(Run{Class: "acme: post-status", Demand: 2, Cores: 2, Peak: 1 << 30, Wall: 3, Own: true})
	if l, _ := c.Learned("acme: post-status"); l.Demand != 2 || l.Peak != 1<<30 {
		t.Fatalf("an own run did not raise the class: %+v", l)
	}
}

// V0.short-class: one long run ends short at once; it takes LearnRuns runs
// without one to come back.
func TestALongRunEndsShortAtOnce(t *testing.T) {
	var c Costs
	run := func(wall float64) resource.Learned {
		c.Learn(Run{Class: "fix", Demand: 1.3, Cores: 1.3, Peak: 1 << 30, Wall: wall, Own: true})
		l, _ := c.Learned("fix")
		return l
	}
	for range resource.OwnRuns {
		run(12)
	}
	if !run(100).Short() {
		t.Fatal("one 100 s run on a busy host ended short")
	}
	if run(200).Short() {
		t.Fatal("short after a 200 s run")
	}
	if run(12).Short() || run(12).Short() {
		t.Fatal("short again too soon")
	}
	if !run(12).Short() {
		t.Fatal("not short again after 3 short runs")
	}
	// A class whose typical run is a minute is not short.
	for range 10 {
		run(60)
	}
	if run(12).Short() {
		t.Fatal("a 60 s class reads as short")
	}
}
