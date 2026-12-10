package resource

import "slices"

// Learned is one class's raw measures.
type Learned struct {
	Demand float64   `json:"demand"`
	Peak   uint64    `json:"peak"`
	Walls  []float64 `json:"walls"`
	Runs   int       `json:"runs"`
	// Streak is how many of the newest runs in a row were instant (wall at
	// most InstantWall), and StreakPeak the highest peak among them
	// (V0.job-class-own-calls): a class mis-learned from another job's hold
	// proves tiny again by its own runs, without the owner's reset.
	Streak     int    `json:"streak,omitempty"`
	StreakPeak uint64 `json:"streakPeak,omitempty"`
}

// WallP90 is the 90th percentile of the last wall times, 0 without any.
func (l Learned) WallP90() float64 {
	if len(l.Walls) == 0 {
		return 0
	}
	w := slices.Clone(l.Walls)
	slices.Sort(w)
	return w[min(len(w)-1, int(0.9*float64(len(w))))]
}

// InstantWall is the longest run, in seconds, that counts as instant
// (V0.admission-blips): a `docker ps` or a `chmod +x` ends long before the
// sampler reads it, so it measures nothing.
const InstantWall = 10.0

// InstantDemand is the demand (cores) an instant run that measured nothing
// teaches: not zero, which reads as a class never learned.
const InstantDemand = 0.01

// Instant says every run the class kept was instant and cost about nothing
// on s: its walls at most InstantWall, its demand and peak under MinShare of
// the host (V0.admission-blips). Such a class is not held to the prior while
// it learns: on 9 Dec `docker ps` waited 20 min at "50 % CPU, 50 % memory".
func (l Learned) Instant(s Signals) bool {
	if l.Runs < 1 || len(l.Walls) == 0 || s.CPU <= 0 || s.Memory == 0 {
		return false
	}
	for _, w := range l.Walls {
		if w > InstantWall {
			return false
		}
	}
	return l.Demand <= MinShare*s.CPU && float64(l.Peak) <= MinShare*float64(s.Memory)
}

// TinyMemory says the class's measured runs prove it uses at most MinShare of
// the host's memory (V0.instant-gate-hold): either every kept run is Instant
// (short and tiny, from the first run), or at least LearnRuns runs kept its
// peak at or under MinShare of the host, or (V0.job-class-own-calls) its
// newest LearnRuns runs in a row were instant with peaks at or under it.
func (l Learned) TinyMemory(s Signals) bool {
	if s.Memory == 0 {
		return false
	}
	if l.Instant(s) {
		return true
	}
	if l.Streak >= LearnRuns && float64(l.StreakPeak) <= MinShare*float64(s.Memory) {
		return true // V0.job-class-own-calls: its newest runs were all instant and tiny
	}
	return l.Runs >= LearnRuns && float64(l.Peak) <= MinShare*float64(s.Memory)
}

// NeedOfLearned is NeedOf for l: an Instant class counts as learned however
// few its runs (V0.admission-blips).
func NeedOfLearned(l Learned, s Signals, n int) Need {
	runs := l.Runs
	if l.Instant(s) {
		runs = max(runs, LearnRuns)
	}
	return NeedOf(l.Demand, l.Peak, runs, s, n)
}
