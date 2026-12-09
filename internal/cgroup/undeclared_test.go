// V0.164 section 12.1: the sampler feeds the detector each thread's working set (not its page cache), and never
// the probe's or the deploy's cgroup. The detector's own rules are tested in internal/learn.
package cgroup

import (
	"fmt"
	"os"
	"path/filepath"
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

func TestD7PageCacheIsNotTheWorkingSet(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	td := threadOf(tr, "t_a")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   20000000 kB\n")
	write(t, filepath.Join(td, "memory.current"), fmt.Sprint(uint64(4.9*gb)))
	write(t, filepath.Join(td, "memory.stat"), "anon 900000000\ninactive_file 3800000000\n")
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(uint64(4.9*gb)))
	l := (&Sampler{Tree: tr, Proc: proc, Cores: 4}).get()
	for _, th := range l.Threads {
		if th.ID == "t_a" {
			if th.Memory != uint64(4.9*gb) || th.Working != uint64(1.1*gb) {
				t.Fatalf("raw %d working %d", th.Memory, th.Working)
			}
			return
		}
	}
	t.Fatal("no thread")
}

func TestD16TheProbeAndTheDeployAreNeverRead(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	for _, n := range []string{"probe", "self-deploy", "t_a"} {
		write(t, filepath.Join(agents, n, "cpu.stat"), "usage_usec 1\n")
		write(t, filepath.Join(agents, n, "memory.current"), "1000000000")
	}
	now := time.Date(2026, 11, 17, 14, 0, 0, 0, time.UTC)
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   20000000 kB\n")
	s := &Sampler{Tree: tr, Proc: proc, Cores: 4, Now: func() time.Time { return now }, Detect: &learn.Detector{}}
	for i := 0; i < 40; i++ {
		now = now.Add(5 * time.Second)
		for _, n := range []string{"probe", "self-deploy", "t_a"} {
			u := uint64(i+1) * 5 * 4_000_000 // 4 cores
			os.WriteFile(filepath.Join(agents, n, "cpu.stat"), []byte(fmt.Sprintf("usage_usec %d\n", u)), 0o644)
		}
		s.Tick()
	}
	var got []string
	for _, f := range s.Detect.Flags() {
		got = append(got, f.Thread)
	}
	if len(got) != 1 || got[0] != "t_a" {
		t.Fatalf("flagged %v: probe and self-deploy are never read", got)
	}
}
