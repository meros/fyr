// V0.rerun-classes (decision 0036 (F)): the owner's rerunnable classes, kept per host; the kill of a job's cgroup; the
// learned peak raised after a kill.
package jobs

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestRaisePeakAfterAKill(t *testing.T) {
	t.Parallel()
	j := &Jobs{KV: kv{}}
	if j.RaisePeak("fyr: make test", 1.2) {
		t.Fatal("raised an unknown class")
	}
	j.CostTable().Put("fyr: make test", resource.Learned{Peak: 1000, Runs: 3})
	if !j.RaisePeak("fyr: make test", 1.2) {
		t.Fatal("not raised")
	}
	if l, _ := j.Learned("fyr: make test"); l.Peak != 1200 {
		t.Fatalf("peak %d", l.Peak)
	}
}
