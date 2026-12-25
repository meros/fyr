package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// busyEvening is a laptop's evening with nine agent threads, seven of them in
// one project, shaped like the job records of one: a build class booked at its
// highest run with page cache (9.8 GB) whose runs mostly take 2 to 3 GB, short
// checks, and now and then a full suite (V0.queue-fast-fair).
func busyEvening() scenario {
	works := func(gbs ...float64) []uint64 {
		out := make([]uint64, len(gbs))
		for i, g := range gbs {
			out[i] = uint64(g * gb)
		}
		return out
	}
	class := func(cpu, peakGB float64, walls []float64, w []uint64) resource.Learned {
		return resource.Learned{Demand: cpu, Peak: uint64(peakGB * gb), Walls: walls, Runs: 50, Own: 50, Works: w}
	}
	s := scenario{name: "busy-evening", idle: 2, params: func(p *simParams) { p.Budget, p.RAM, p.SwapCap = 18*gb, 30*gb, 4*gb },
		learned: map[string]resource.Learned{
			"nextest":    class(2.7, 9.8, []float64{230, 150, 320, 740, 800, 110, 90, 23, 92, 160}, works(2.2, 1.5, 2.6, 7.0, 3.1, 1.2, 2.2, 0.6, 1.9, 2.8)),
			"clippy":     class(3.0, 2.5, []float64{67, 22, 107, 34, 30, 76, 45, 51, 40, 60}, works(1.1, 0.8, 1.6, 1.0, 1.1, 1.3, 0.9, 1.1, 1.0, 1.2)),
			"full suite": class(3.5, 7.0, []float64{700, 800, 650, 900, 720}, works(5.0, 5.5, 4.8, 5.8, 5.2)),
		}}
	for i := range 9 {
		th := fmt.Sprintf("t%d", i)
		at := time.Duration(i) * 25 * time.Second
		for k := range 6 {
			u := unit(th, fmt.Sprintf("%s-%d", th, k), "nextest", kAdmitted, at, 2, 2.2, 240)
			switch {
			case k%3 == 1:
				u = unit(th, fmt.Sprintf("%s-%d", th, k), "clippy", kAdmitted, at, 3, 1.1, 130)
			case k == 3 && i%4 == 0:
				u = unit(th, fmt.Sprintf("%s-%d", th, k), "full suite", kAdmitted, at, 3.5, 5.2, 2400)
			}
			if k > 0 { // the agent reads the result and edits, then runs the next
				u.After, u.At = fmt.Sprintf("%s-%d", th, k-1), 45*time.Second+time.Duration(i*7)*time.Second
			}
			s.units = append(s.units, u)
		}
	}
	s.group = func(th string) string {
		if th == "t7" || th == "t8" {
			return "small"
		}
		return "large"
	}
	return s
}

// waits are the jobs' mean and highest wait, and the small project's mean.
func (r simResult) waits() (mean, small, most time.Duration) {
	var sum, sumSmall time.Duration
	n := 0
	for _, u := range r.units {
		sum += u.waited
		most = max(most, u.waited)
		if u.Thread == "t7" || u.Thread == "t8" {
			sumSmall += u.waited
			n++
		}
	}
	return sum / time.Duration(len(r.units)), sumSmall / time.Duration(n), most
}

func TestSimBusyEveningWaits(t *testing.T) {
	t.Parallel()
	res := runScenario(t, busyEvening())
	mean, small, most := res.waits()
	t.Logf("done %d/%d in %s (no Fyr %s), waits: mean %s, small project %s, highest %s; froze %d, killed %d, critical %d s (no Fyr %d s)",
		res.done, res.jobs, res.makespan, res.noFyr, mean.Round(time.Second), small.Round(time.Second), most.Round(time.Second), res.freezes, res.killed, res.critSecs, res.noFyrCrit)
	// Before V0.queue-fast-fair: mean 5m24s, small project 5m49s, 5 jobs not
	// done in time. The bounds leave room for a change of the model.
	if res.done != res.jobs || res.makespan > res.noFyr {
		t.Errorf("done %d of %d in %s, want all and no later than without Fyr (%s)", res.done, res.jobs, res.makespan, res.noFyr)
	}
	if mean > 3*time.Minute || small > mean+time.Minute || most > 25*time.Minute {
		t.Errorf("waits: mean %s, small project %s, highest %s", mean, small, most)
	}
	for k, v := range res.viol {
		t.Errorf("%s: %v", k, v)
	}
}
