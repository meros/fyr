package jobs

import "slices"

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[len(s)/2]
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

// frozenMax bounds how much a freeze raises a run's demand: a run frozen for
// all but a tenth of its wall counts that tenth.
const frozenMax = 10.0

// ran is the seconds of wall a job could run: wall less the time it was
// frozen (cgroup.Reading.Frozen), at least wall/frozenMax. A frozen task is
// not runnable and shows no CPU stall, so a demand over the whole wall would
// teach a smaller class after each freeze (V0.job-cpu-uncapped). A cpu.max's
// throttling shows as CPU stall, which the demand already corrects for.
func ran(wall, frozen float64) float64 {
	return max(wall-max(0, frozen), wall/frozenMax)
}

// frozenSince is the seconds between two readings' frozen counters; 0 when
// the counter went back (a leaf was made again).
func frozenSince(from, to uint64) float64 {
	if to < from {
		return 0
	}
	return float64(to-from) / 1e6
}
