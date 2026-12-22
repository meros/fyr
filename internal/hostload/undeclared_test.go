// V0.164 section 12.1: the sampler feeds the detector each thread's working set (not its page cache), and never
// the probe's or the deploy's cgroup. The detector's own rules are tested in internal/learn.
package hostload

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/learn"
)

func TestD7PageCacheIsNotTheWorkingSet(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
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
	tr := cgroup.Setup(o)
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
