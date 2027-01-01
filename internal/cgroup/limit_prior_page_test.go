package cgroup

import (
	"fmt"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// V0.prior-page-round: a budget whose Nth part is no whole number of pages
// (15126 MB on 3 slots, a parent's limit on its way down) gives a job of a
// class not learned yet a memory.high of whole pages that is not below the
// prior, so limit-under-prior hears no violation.
func TestJobLimitAtThePriorIsNotUnderItByARounding(t *testing.T) {
	t.Parallel()
	const page = 4096
	for _, pages := range []uint64{15126 << 8, 15126<<8 + 1, 15126<<8 + 2} { // each remainder by 3
		budget := pages * page
		tr, _, parent, agents, _ := parentTree(t)
		write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(budget))
		write(t, filepath.Join(parent, "memory.current"), fmt.Sprint(uint64(11899)<<20)) // less free than the prior
		job := filepath.Join(agents, "t_a", JobDir)
		write(t, filepath.Join(job, "memory.current"), "0")
		write(t, filepath.Join(job, "memory.high"), "max")
		var calls int
		g := &JobGroups{Tree: tr, Proc: t.TempDir(), Cores: 8, N: 3, Limit: guard.JobLimit,
			Size: func(string, bool) resource.JobSize { return resource.JobSize{Class: "new"} },
			Limited: func(_, _, why, high string, b uint64, _ int) {
				calls++
				hi, err := strconv.ParseUint(high, 10, 64)
				prior := resource.Prior(resource.Signals{Memory: b}, 3).Mem
				if err != nil || why != "prior" || b != budget || hi < prior || hi >= prior+page || hi%page != 0 {
					t.Errorf("budget %d: high=%s why=%s, want the prior %d in whole pages, not below it", b, high, why, prior)
				}
			}}
		g.sizeJob("t_a", job, false)
		if calls != 1 {
			t.Fatalf("Limited heard %d limits, want 1", calls)
		}
	}
}
