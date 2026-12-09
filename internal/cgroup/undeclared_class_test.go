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

// V0.late-admission: each flagged episode's class is asked once on the tick
// (it may read a package.json) and carried on the flag the engine reads.
func TestSamplerNamesTheClassOfEachEpisodeOnce(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	asked := map[string]int{}
	classOf := func(th string, start time.Time, _ string) (string, string) {
		asked[th]++
		if th == "a" {
			return "yarn smoke", "yarn smoke"
		}
		return "", ""
	}
	s := &Sampler{Detect: flagged(t, t0, "a", "b"), ClassOf: classOf}
	s.classify()
	s.classify()
	if asked["a"] != 1 {
		t.Fatalf("a named %d times", asked["a"])
	}
	if asked["b"] != 2 {
		t.Fatalf("an episode without a class is asked again on the next tick: %d", asked["b"])
	}
	got := map[string]string{}
	for _, u := range s.Undeclared() {
		got[u.Thread] = u.Class + "|" + u.Needle
	}
	if got["a"] != "yarn smoke|yarn smoke" || got["b"] != "|" {
		t.Fatalf("flags %v", got)
	}
	// A new episode of the thread is named again.
	s.Detect = flagged(t, t0.Add(time.Hour), "a")
	if u := s.Undeclared(); len(u) != 1 || u[0].Class != "" {
		t.Fatalf("a new episode kept the old class: %+v", u)
	}
	s.classify()
	if asked["a"] != 2 {
		t.Fatal("a new episode was not named")
	}
}
