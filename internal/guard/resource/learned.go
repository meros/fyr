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
	// Own is how many runs were measured from the command's own start to its
	// own end with no other heavy command beside it (V0.short-class). The
	// first OwnRuns of them are kept in OwnDemand, OwnPeak and OwnWalls, and
	// then replace Demand, Peak and Walls: what a class learned from its
	// thread's hold (another job's wall and memory) goes without the owner's
	// reset. V0.own-run-peak: stored as clean*, so the runs counted while their
	// peak was read wrong (own*) are counted anew.
	Own       int       `json:"clean,omitempty"`
	OwnDemand float64   `json:"cleanDemand,omitempty"`
	OwnPeak   uint64    `json:"cleanPeak,omitempty"`
	OwnWalls  []float64 `json:"cleanWalls,omitempty"`
}

// OwnRuns is how many own runs a class needs before they replace what its
// holds taught it, and before it can be Short (V0.short-class). It is more
// than LearnRuns: a build that fails fast three times is still a build.
const OwnRuns = 5

// ShortWall is the median own run, in seconds, up to which a class is short,
// and ShortLost the run that ends it at once (V0.short-class).
const (
	ShortWall = 30.0
	ShortLost = 120.0
)

// Short says the class typically ends within seconds (V0.short-class): its own
// runs are known, their median is at most ShortWall, and none of the newest
// LearnRuns took longer than ShortLost. It says nothing of the memory.
func (l Learned) Short() bool {
	if l.Own < OwnRuns || len(l.Walls) < LearnRuns {
		return false
	}
	for _, w := range l.Walls[len(l.Walls)-LearnRuns:] {
		if w > ShortLost {
			return false
		}
	}
	w := slices.Clone(l.Walls)
	slices.Sort(w)
	return w[len(w)/2] <= ShortWall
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
