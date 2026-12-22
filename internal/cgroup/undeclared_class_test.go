package cgroup

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

// flagged makes a detector that flags threads at t (FlagNow after a seeding
// reading and one over the memory threshold).
func flagged(t *testing.T, at time.Time, threads ...string) *learn.Detector {
	t.Helper()
	d := &learn.Detector{}
	capa := resource.Capacity{CPU: 4, Memory: 14e9}
	read := func(at time.Time, work uint64) {
		var rs []learn.Reading
		for _, th := range threads {
			rs = append(rs, learn.Reading{Thread: th, Work: work})
		}
		d.Observe(at, learn.DetectInput{Capacity: &capa, Config: learn.DefaultUndeclared, Reads: rs})
	}
	read(at.Add(-10*time.Second), 1e8)
	read(at.Add(-5*time.Second), 4e9)
	for range threads {
		if d.FlagNow(at) == "" {
			t.Fatal("nothing flagged")
		}
	}
	return d
}
