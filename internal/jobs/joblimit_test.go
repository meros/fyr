// V0.job-limits (decision 0036 (C)): a job sizes itself. The CLI starts in the
// thread's cli/ leaf, so the thread's cgroup can enable cpu and memory for its
// children; a job moved into job/ or undeclared/ gets memory.high from its
// class's learned peak and cpu.max from its learned demand, both lifted while
// the agents' swap is nearly full. The cgroupfs and /proc are plain directories.
package jobs

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// TestJL4 (undeclared work of an unknown class gets the free budget) went with
// V0.freeze-charge: see TestFreezeChargeUndeclaredWorkOfAnUnknownClassGetsNoLimit.

func TestJL5RaisePeakAndSizeOf(t *testing.T) {
	t.Parallel()
	j := &Jobs{}
	j.CostTable().Put("fyr: make test-go", resource.Learned{Demand: 2.9, Peak: 1000, Runs: 3})
	j.RaiseOverrun("fyr: make test-go")
	j.RaiseOverrun("unknown")
	if l, _ := j.Learned("fyr: make test-go"); l.Peak != 1200 {
		t.Fatalf("peak %d", l.Peak)
	}
	j.mu.Lock()
	j.projects = map[string]string{"t_a": "fyr"}
	j.mu.Unlock()
	j.Saw("t_a", "make test-go")
	if z := j.SizeOf("t_a", false); !z.Known || z.Class != "fyr: make test-go" || z.Peak != 1200 || z.Demand != 2.9 {
		t.Fatalf("size %+v", z)
	}
	if z := j.SizeOf("t_b", false); z.Known || z.Class != "" {
		t.Fatalf("size of a thread without a class %+v", z)
	}
}
