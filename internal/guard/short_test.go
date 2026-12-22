package guard

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// shortClass is a class of 12 s runs at cores and gigabytes, all its own.
func shortClass(cores float64, mem uint64) resource.Learned {
	return resource.Learned{Demand: cores, Peak: mem, Walls: []float64{12, 12, 18, 12, 12}, Runs: 5, Own: 5}
}

func heldAt(owner string, since time.Time) resource.Holder {
	h := holderOf(owner)
	h.Since = since
	return h
}

// V0.short-class: a job of seconds does not wait for a share of the CPU or of
// the memory budget, nor for the slowdown; a class of minutes with the same
// use still does.
func TestAShortJobDoesNotWaitForTheBudget(t *testing.T) {
	a, h, j := setup(2)
	a.Pool.(*slots.Pool).SetBudget(resource.Factors{CPU: 0.5, Mem: 0.5}, "")
	slow := 1.8
	h.sig.Slowdown = &slow
	held := []resource.Holder{holderOf("a"), holderOf("b")}
	head := holderOf("fix")
	key := "fix/" + resource.Test
	l := shortClass(1.3, 1*gb)
	j.learned[key] = l
	if ok, why, _ := a.Admit(head, held); !ok {
		t.Fatalf("a short job waited: %s", why)
	}
	if !a.Backfill(holderOf("big"), head, held) {
		t.Fatal("a short job did not backfill")
	}
	for name, bad := range map[string]resource.Learned{
		"not measured by itself": {Demand: 1.3, Peak: 1 * gb, Walls: l.Walls, Runs: 9},
		"a minute long":          {Demand: 1.3, Peak: 1 * gb, Walls: []float64{60, 60, 60, 60, 60}, Runs: 9, Own: 9},
		"large":                  shortClass(1.3, 4*gb),
	} {
		j.learned[key] = bad
		if ok, _, _ := a.Admit(head, held); ok {
			t.Errorf("%s: admitted past a full budget", name)
		}
	}
	j.learned[key] = l
	p := head
	p.Priority = true
	if a.Short(p, held) {
		t.Error("a priority hold read as short")
	}
	p = head
	p.Instances = 2
	if a.Short(p, held) {
		t.Error("a second run at once read as short")
	}
}

// V0.short-class: the memory protections stay.
func TestAShortJobWaitsForRealMemory(t *testing.T) {
	a, h, j := setup(2)
	a.Pool.(*slots.Pool).SetBudget(resource.Factors{CPU: 0.5, Mem: 0.5}, "")
	held := []resource.Holder{holderOf("a"), holderOf("b")}
	head := holderOf("fix")
	j.learned["fix/"+resource.Test] = shortClass(1.3, 1*gb)
	low := 0.12 // 10 % is the reserve: 0.3 GB is free above it
	good := h.sig
	for name, set := range map[string]func(*resource.Signals){
		"critical stall":     func(s *resource.Signals) { s.AgentsStall = resource.StallCritical },
		"little really free": func(s *resource.Signals) { s.Headroom = &low },
		"near oomd's limit":  func(s *resource.Signals) { u := 80.0; s.UnitStall, s.OomdLimit = &u, 85 },
		"short, swap full":   func(s *resource.Signals) { s.Headroom, s.SwapFull = &low, true },
	} {
		h.sig = good
		set(&h.sig)
		if ok, _, _ := a.Admit(head, held); ok {
			t.Errorf("%s: admitted", name)
		}
	}
}

// V0.short-class: the lane is half the CPU, one job while the host thrashes,
// and one job of any size always fits it.
func TestTheShortLaneIsCapped(t *testing.T) {
	a, h, j := setup(2)
	held := []resource.Holder{heldAt("a", now), heldAt("b", now)}
	for _, o := range []string{"s1", "s2", "s3", "s4"} {
		j.learned[o+"/"+resource.Test] = shortClass(1.3, 1*gb)
	}
	n := 0
	for _, o := range []string{"s1", "s2", "s3", "s4"} {
		if ok, _, _ := a.Admit(holderOf(o), held); ok {
			held = append(held, heldAt(o, now))
			n++
		}
	}
	if n != 3 {
		t.Fatalf("%d short jobs of 1.3 cores ran at once on 8 cores, want 3", n)
	}
	slow := 3.5
	h.sig.Slowdown = &slow
	if ok, _, _ := a.Admit(holderOf("s4"), held[:3]); ok {
		t.Fatal("a second short job started on a thrashing host")
	}
	if ok, _, _ := a.Admit(holderOf("s4"), held[:2]); !ok {
		t.Fatal("no short job runs on a thrashing host")
	}
	j.learned["big/"+resource.Test] = shortClass(6, 1*gb)
	if ok, _, _ := a.Admit(holderOf("big"), held[:2]); !ok {
		t.Fatal("a short job larger than the lane never runs")
	}
}

type sameClass struct{ *fakeJobs }

func (sameClass) ClassOf(thread, _ string) string { return thread[:1] }

// V0.short-class: a short class one of whose jobs still runs after ShortLost
// is turning out long, and loses the lane now.
func TestAnOverlongJobEndsItsClasssLane(t *testing.T) {
	a, _, j := setup(2)
	a.Jobs = sameClass{j}
	j.learned["s"] = shortClass(1.3, 1*gb)
	held := []resource.Holder{heldAt("a", now), heldAt("b", now), heldAt("s1", now.Add(-60*time.Second))}
	if ok, why, _ := a.Admit(holderOf("s2"), held); !ok {
		t.Fatalf("waited beside a 60 s run: %s", why)
	}
	held[2].Since = now.Add(-3 * time.Minute)
	if ok, _, _ := a.Admit(holderOf("s2"), held); ok {
		t.Fatal("a class with a 3 min run still used the lane")
	}
}

// V0.short-class: short jobs do not keep the head out for good: once it has
// waited ShortYield their CPU does not count against it.
func TestTheHeadIsNotStarvedByShortJobs(t *testing.T) {
	a, _, j := setup(2)
	j.learned["long/"+resource.Test] = resource.Learned{Demand: 6, Peak: 2 * gb, Walls: []float64{600}, Runs: 5}
	j.learned["s1/"+resource.Test] = shortClass(1.5, 1*gb)
	j.learned["s2/"+resource.Test] = shortClass(1.5, 1*gb)
	held := []resource.Holder{heldAt("s1", now), heldAt("s2", now)}
	if ok, _, _ := a.Admit(heldAt("long", now), held); ok {
		t.Fatal("9 of 8 cores fitted at once")
	}
	if ok, why, _ := a.Admit(heldAt("long", now.Add(-ShortYield)), held); !ok {
		t.Fatalf("the head still waits for short jobs after %v: %s", ShortYield, why)
	}
}
