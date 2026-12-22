package guard

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// replayJob is one heavy command of a replay: when it asks, and what it does
// alone on the host.
type replayJob struct {
	Class  string  `json:"class"`
	At     float64 `json:"at"` // seconds
	Wall   float64 `json:"wall"`
	Demand float64 `json:"demand"`
	Peak   float64 `json:"peak"`
	// After is the job (its index) that must end first: the same agent's last
	// command. 0 is none.
	After int `json:"after"`

	left          float64
	began, waited float64
	ended         bool
}

type replayHost struct {
	sig  resource.Signals
	jobs map[string]*replayJob
	cls  map[string]resource.Learned
}

func (h *replayHost) Signals() resource.Signals                 { return h.sig }
func (h *replayHost) Undeclared() []resource.Undeclared         { return nil }
func (h *replayHost) Learned(c string) (resource.Learned, bool) { l, ok := h.cls[c]; return l, ok }
func (h *replayHost) ClassOf(o, _ string) string                { return h.jobs[o].Class }
func (h *replayHost) Qualify(_, c string) string                { return c }
func (h *replayHost) RaisePeak(string, float64) bool            { return false }
func (h *replayHost) LiveUse(string) (float64, uint64, bool)    { return 0, 0, false }
func (h *replayHost) Active(string) (time.Time, bool)           { return time.Time{}, false }

type replayResult struct {
	short, long       []float64 // waits, by the class's median wall
	critical          int       // seconds with no memory above zero
	load              float64   // mean cores asked for
	maxLoad, longDone float64   // most cores asked for; the mean long job's turnaround
}

// replay runs jobs through the real pool, admission and budget controller on a
// host that shares its cores among the running jobs. lane false is the same
// code with no class known by its own runs, so none is short.
func replay(jobs []replayJob, lane bool) replayResult {
	const cores, mem = 8.0, 24e9
	h := &replayHost{jobs: map[string]*replayJob{}, cls: map[string]resource.Learned{}}
	for _, j := range jobs {
		l := h.cls[j.Class]
		l.Demand, l.Peak, l.Runs = max(l.Demand, j.Demand), max(l.Peak, uint64(j.Peak)), l.Runs+1
		l.Walls = append(l.Walls, j.Wall)
		if lane {
			l.Own = resource.OwnRuns
		}
		h.cls[j.Class] = l
	}
	median := map[string]float64{}
	for c, l := range h.cls {
		w := slices.Clone(l.Walls)
		slices.Sort(w)
		median[c] = w[len(w)/2]
		// The class's spread, a typical run the newest: what a long newest run
		// does is tested apart.
		l.Walls = []float64{w[0], pctl(w, .3), pctl(w, .7), pctl(w, .9), median[c], median[c], median[c]}
		h.cls[c] = l
	}
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	start := now
	pool := slots.New(2)
	pool.SetUnwatched()
	pool.Now = func() time.Time { return now }
	a := NewAdmission(pool, 2, h, h, 0, 0)
	a.Now = pool.Now
	pool.Install(a)
	aimd := &AIMD{N: 2}
	running := map[string]*replayJob{}
	begin := func(o string) {
		j := h.jobs[o]
		j.began = now.Sub(start).Seconds()
		j.waited, j.left = j.began-j.At, j.Wall*j.Demand
		running[o] = j
	}
	pool.OnGrant = func(o, _ string) { begin(o) }
	var res replayResult
	next, slow := 0, 1.0
	var todo []int // jobs whose time has come, some behind their agent's last
	step := func(s int) {
		now = start.Add(time.Duration(s) * time.Second)
		demand, used := 0.0, 3e9
		for _, j := range running {
			demand += j.Demand
			used += j.Peak * min(1, (now.Sub(start).Seconds()-j.began)/(0.3*j.Wall)+0.1)
		}
		res.load, res.maxLoad = res.load+demand, max(res.maxLoad, demand)
		slow = slow*0.8 + 0.2*max(1, demand/cores)
		room := max(0, 1-used/mem)
		stall := resource.StallOK
		if used > mem {
			stall = resource.StallCritical
			res.critical++
		}
		sl := slow
		h.sig = resource.Signals{Provider: "cgroup", Slowdown: &sl, Headroom: &room, Stall: resource.StallOK, AgentsStall: stall, CPU: cores, Memory: mem}
		var ended []string
		for o, j := range running {
			if j.left -= j.Demand / max(1, demand/cores); j.left <= 0 {
				ended = append(ended, o)
			}
		}
		slices.Sort(ended)
		for _, o := range ended {
			j := running[o]
			delete(running, o)
			j.ended = true
			if median[j.Class] <= resource.ShortWall {
				res.short = append(res.short, j.waited)
			} else {
				res.long = append(res.long, j.waited)
				res.longDone += now.Sub(start).Seconds() - j.At
			}
			pool.Release(o)
		}
		for next < len(jobs) && jobs[next].At <= float64(s) {
			todo = append(todo, next)
			next++
		}
		ready := todo
		todo = nil
		for _, i := range ready {
			j := &jobs[i]
			if j.After > 0 && !jobs[j.After].ended {
				todo = append(todo, i)
				continue
			}
			j.At = max(j.At, float64(s)) // its agent asks now
			o := fmt.Sprintf("t%d", i)
			h.jobs[o] = j
			if held, _ := pool.Acquire(o, resource.Test); held {
				begin(o)
			}
		}
		if s%10 == 0 { // the engine's tick
			if m := Budget(aimd, BudgetIn{Now: now, Snapshot: pool.Snapshot(), Old: pool.Budget(), LastGrant: pool.LastGrant(), Signals: h.sig}); m.Set {
				pool.SetBudget(m.F, m.Why)
			}
			pool.Fill()
		}
	}
	s := 0
	for ; next < len(jobs) || len(todo) > 0 || len(running) > 0 || len(pool.Snapshot().Waiting) > 0; s++ {
		if s > 2_000_000 {
			panic("the replay does not end")
		}
		step(s)
	}
	res.load /= float64(s)
	res.longDone /= float64(max(1, len(res.long)))
	return res
}

func pctl(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Clone(v)
	slices.Sort(v)
	return v[min(len(v)-1, int(q*float64(len(v))))]
}

// busyDay is a busy host's mix over eight hours: test suites and builds of
// minutes, and checks of seconds at one to two and a half cores.
func busyDay() []replayJob {
	r := rand.New(rand.NewSource(22))
	kinds := []struct {
		class              string
		n                  int
		wall, demand, peak float64
	}{
		{"make test", 40, 400, 4, 3.2e9}, {"cargo build", 40, 500, 2, 2.2e9}, {"yarn smoke", 40, 250, 2, 4.7e9},
		{"cargo nextest", 40, 500, 1, 2e9},
		{"yarn fix", 70, 15, 1.3, 1e9}, {"tsc", 70, 8, 2, 1.5e9}, {"yarn test one", 100, 8, 1.5, 0.9e9}, {"yarn gen", 20, 25, 1.5, 1.8e9},
	}
	var out []replayJob
	for _, k := range kinds {
		for range k.n {
			f := 0.5 + r.Float64()
			out = append(out, replayJob{Class: k.class, At: r.Float64() * 8 * 3600, Wall: k.wall * f, Demand: k.demand, Peak: k.peak})
		}
	}
	slices.SortFunc(out, func(a, b replayJob) int {
		if a.At < b.At {
			return -1
		}
		return 1
	})
	return out
}

// V0.short-class: through the real pool, a day's checks of seconds wait about
// nothing, the long jobs finish no later than a tenth, and memory stalls no
// more. FYR_REPLAY=<file> (a JSON list of replayJob) replays a host's own day.
func TestShortJobsDoNotWaitInABusyDay(t *testing.T) {
	jobs := busyDay()
	file := os.Getenv("FYR_REPLAY")
	if file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		jobs = nil
		if err := json.Unmarshal(raw, &jobs); err != nil {
			t.Fatal(err)
		}
	}
	was, is := replay(slices.Clone(jobs), false), replay(slices.Clone(jobs), true)
	for _, x := range []struct {
		name string
		r    replayResult
	}{{"before", was}, {"after", is}} {
		t.Logf("%-6s short n=%d wait p50=%.0f p90=%.0f max=%.0f s; long n=%d p50=%.0f p90=%.0f s, turnaround %.0f s; critical %d s; cores asked mean %.2f max %.1f", x.name,
			len(x.r.short), pctl(x.r.short, .5), pctl(x.r.short, .9), pctl(x.r.short, 1), len(x.r.long), pctl(x.r.long, .5), pctl(x.r.long, .9), x.r.longDone, x.r.critical, x.r.load, x.r.maxLoad)
	}
	if file != "" {
		return
	}
	if p := pctl(was.short, .9); p < 60 {
		t.Fatalf("the day is not busy: nine of ten short jobs waited at most %.0f s before", p)
	}
	if p := pctl(is.short, .9); p > 2 {
		t.Errorf("nine of ten short jobs wait up to %.0f s, want 2", p)
	}
	if is.longDone > 1.1*was.longDone {
		t.Errorf("a long job takes %.0f s, was %.0f", is.longDone, was.longDone)
	}
	if is.critical > was.critical {
		t.Errorf("%d s of critical stall, was %d", is.critical, was.critical)
	}
}
