package learn

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// Admission counts the memory a class's runs typically need; one large run
// and the page cache no longer book it for every later one (V0.queue-fast-fair).
func TestNeedIsTheTypicalWorkingSet(t *testing.T) {
	t.Parallel()
	c := &Costs{}
	run := func(peak, work uint64) {
		c.Learn(Run{Class: "x", Demand: 1, Cores: 1, Peak: peak, Work: work, Wall: 60, Own: true})
	}
	run(4e9, 2e9)
	run(4e9, 2e9)
	if l, _ := c.Learned("x"); l.NeedPeak() != l.Peak {
		t.Fatalf("two runs say too little, need %d", l.NeedPeak())
	}
	run(12e9, 9e9)
	if l, _ := c.Learned("x"); l.NeedPeak() != 9e9 {
		t.Fatalf("of three runs the highest counts, need %d", l.NeedPeak())
	}
	for range 7 {
		run(4e9, 2.5e9)
	}
	l, _ := c.Learned("x")
	if l.NeedPeak() != 2.5e9 {
		t.Fatalf("need %d", l.NeedPeak())
	}
	if l.Peak < 5e9 {
		t.Fatalf("the peak a job's memory.high is sized from keeps the cache: %d", l.Peak)
	}
	c.RaisePeak("x", 1.2, false) // a hit of memory.high
	if l, _ := c.Learned("x"); l.NeedPeak() != 2.5e9 {
		t.Fatalf("a limit hit raised the need to %d", l.NeedPeak())
	}
	c.RaisePeak("x", 1.2, true) // killed for its memory
	if l, _ := c.Learned("x"); l.NeedPeak() != 3e9 {
		t.Fatalf("a kill left the need at %d", l.NeedPeak())
	}
	for range 2 * resource.KeepWorks { // a hold that others shared teaches no need
		c.Learn(Run{Class: "x", Demand: 1, Cores: 1, Peak: 9e9, Work: 9e9, Wall: 60, Shared: true})
	}
	if l, _ := c.Learned("x"); len(l.Works) != resource.KeepWorks || l.NeedPeak() != 3e9 {
		t.Fatalf("shared runs: %d kept, need %d", len(l.Works), l.NeedPeak())
	}
}
