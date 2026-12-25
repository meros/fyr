package jobs

import (
	"testing"

	"github.com/meros/fyr/internal/cgroup"
)

func TestWorkedLeavesThePageCacheOut(t *testing.T) {
	t.Parallel()
	o := &ownRun{r: cgroup.Reading{Mem: 1e9, Work: 5e8}, work: 2e9, mem: 5e9, reads: 6}
	if got := o.worked(4e9); got != 15e8 {
		t.Fatalf("cache of 2.5 GB counted: %d", got)
	}
	if got := o.worked(6e9); got != 35e8 { // 2 GB above the highest reading
		t.Fatalf("a spike between two readings: %d", got)
	}
	o.reads = 1
	if got := o.worked(4e9); got != 4e9 {
		t.Fatalf("a run too short to read: %d", got)
	}
}
