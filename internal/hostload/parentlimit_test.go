// V0.parent-memory-limit: when a parent of the agents' cgroup (fyr.slice)
// holds a smaller memory.high than the agents' own, GET /api/load's capacity
// is that limit and its headroom counts the parent's working set, the builds
// beside the agents included; the limit is read again on each sample.
package hostload

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
)

func TestParentLimitHeadroomCountsTheSiblings(t *testing.T) {
	t.Parallel()
	const g = uint64(1) << 30
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	parent := filepath.Join(o.FS, "system.slice") // stands in for fyr.slice
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 1.00 1.00 1/10 1\n")
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   20000000 kB\n")
	write(t, filepath.Join(agents, "memory.high"), fmt.Sprint(18*g))
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(5*g))
	write(t, filepath.Join(agents, "memory.stat"), fmt.Sprintf("anon %d\ninactive_file %d\n", 3*g, 1*g)) // working set 4 GB
	// 10 GB of nix builds beside the agents: the parent holds 15 GB, 1 GB of it inactive cache.
	write(t, filepath.Join(parent, "memory.current"), fmt.Sprint(15*g))
	write(t, filepath.Join(parent, "memory.stat"), fmt.Sprintf("anon %d\ninactive_file %d\n", 12*g, 1*g))
	write(t, filepath.Join(parent, "memory.high"), "max")
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	s := &Sampler{Tree: tr, Proc: proc, Cores: 4, Now: func() time.Time { return now }}
	headroom := func(want uint64, h float64) {
		t.Helper()
		now = now.Add(time.Minute) // past MinGap: a new sample
		l := s.Get()
		if l.Capacity == nil || l.Capacity.Memory != want || l.Headroom == nil || fmt.Sprintf("%.3f", *l.Headroom) != fmt.Sprintf("%.3f", h) {
			t.Fatalf("capacity %v headroom %v, want %d and %.3f", l.Capacity, l.Headroom, want, h)
		}
	}
	headroom(18*g, 14.0/18) // parent at max: as before, the agents' own
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(16*g))
	headroom(16*g, 2.0/16) // 16 GB less the parent's 14 GB working set
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(22*g))
	headroom(18*g, 14.0/18) // locked: above the agents' own, which binds again
}
