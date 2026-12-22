// V0.164 section 12.1: the sampler feeds the detector each thread's working set (not its page cache), and never
// the probe's or the deploy's cgroup. The detector's own rules are tested in internal/learn.
package cgroup

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

const gb = 1e9

// desk is the 4-core, 14 GB host of the spec: thresholds 1.0 core and 1.12 GB, window 45 s.
var desk = resource.Capacity{CPU: 4, Memory: 14e9}

type sim struct {
	t    *testing.T
	d    *learn.Detector
	now  time.Time
	cap  resource.Capacity
	cfg  learn.UndeclaredConfig
	adm  map[string]bool
	gone map[string]bool // V0.episode-frozen: frozen work whose processes ended
	ends []learn.Episode
}

func newSim(t *testing.T) *sim {
	s := &sim{t: t, d: &learn.Detector{}, now: time.Date(2026, 11, 17, 14, 0, 0, 0, time.UTC), cap: desk, cfg: learn.DefaultUndeclared, adm: map[string]bool{}, gone: map[string]bool{}}
	s.d.OnEnd = func(e learn.Episode) { s.ends = append(s.ends, e) }
	return s
}

// tick feeds one reading per 5 s for secs seconds: the thread's cores and working set.
func (s *sim) run(thread string, secs int, cpu float64, work float64) {
	s.t.Helper()
	for i := 0; i < secs/5; i++ {
		s.now = s.now.Add(5 * time.Second)
		c := cpu
		s.d.Observe(s.now, learn.DetectInput{Capacity: &s.cap, Config: s.cfg, Reads: []learn.Reading{{Thread: thread, CPU: &c, Work: uint64(work)}}, Admitted: s.adm,
			Gone: func(th string) bool { return s.gone[th] }})
	}
}

// seed is the first reading of a thread: no CPU yet.
func (s *sim) seed(thread string, work float64) {
	s.d.Observe(s.now, learn.DetectInput{Capacity: &s.cap, Config: s.cfg, Reads: []learn.Reading{{Thread: thread, Work: uint64(work)}}, Admitted: s.adm})
}

func (s *sim) flag(thread string) *learn.Flag {
	for _, f := range s.d.Flags() {
		f := f
		if f.Thread == thread {
			return &f
		}
	}
	return nil
}
