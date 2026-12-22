// Decision 0029 slice S1 (#185): the host's capacity and the portable signals (slowdown, memory headroom as a share,
// the memory stall level), read by the provider the host supports, and a record per slot hold. The cgroupfs and /proc
// here are plain directories.
package cgroup

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/learn"
)

func memPSI(full float64) string {
	return fmt.Sprintf("some avg10=%.2f avg60=0.00 avg300=0.00 total=1\nfull avg10=%.2f avg60=0.00 avg300=0.00 total=1\n", full, full)
}

func TestS1CapacityIsReadFromTheHost(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:    8000000 kB\n")
	// cpu.max 4 cores, but the cpuset allows 2: the smaller wins; memory.high is the memory.
	write(t, filepath.Join(agents, "cpuset.cpus.effective"), "0-1\n")
	c := Capacity(tr, proc, 8, 0.8)
	if c.CPU != 2 || c.Memory != 13<<30 {
		t.Fatalf("with cgroups %+v", c)
	}
	// Without a tree: the CPU count and 80 % of the RAM.
	c = Capacity(nil, proc, 8, 0.8)
	if c.CPU != 8 || c.Memory != uint64(0.8*32000000*1024) {
		t.Fatalf("without cgroups %+v", c)
	}
}

func TestS1SlowdownIsTheMedianOfTheLastThreeAndFollowsTheHostsFit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	var sd Slowdown
	for _, v := range []float64{1.0, 9.0, 1.2, 1.4} {
		sd.Add(now, v, nil)
	}
	if v := sd.Value(now, nil); v == nil || *v != 1.4 { // median of 9.0, 1.2, 1.4
		t.Fatalf("median %v", v)
	}
	if v := sd.Value(now.Add(time.Minute), nil); v != nil {
		t.Fatalf("a stale probe still counts: %v", *v)
	}
	// This host learns that PSI 85 % means about 4×: a calm probe under that pressure reads 4.
	hi := 85.0
	for i := 0; i < 20; i++ {
		sd.Add(now, 4, &hi)
	}
	sd.Add(now, 1.1, nil)
	sd.Add(now, 1.1, nil)
	sd.Add(now, 1.1, nil)
	if v := sd.Value(now, &hi); v == nil || *v != 4 {
		t.Fatalf("fit %v", v)
	}
	lo := 15.0
	if v := sd.Value(now, &lo); v == nil || *v != 1.1 { // no fit for 10–20 %: the probe alone
		t.Fatalf("no fit %v", v)
	}
}

type kv map[string]string

func (m kv) GetKV(k string) (string, error) { return m[k], nil }
func (m kv) SetKV(k, v string) error        { m[k] = v; return nil }

// Decision 0029 S3 (#187): each finished record teaches its class: an EMA of demand (half weight when starved), a
// decaying max of the peak, the last ten wall times; kept in the store; Reset forgets a class. A waiting thread's
// class is the heavy command it named (slot_acquire's command or the refused one).
func TestS3JobsLearnPerClass(t *testing.T) {
	t.Parallel()
	store := kv{}
	j := &Jobs{KV: store, Project: func(string) string { return "fyr" }}
	rec := func(class string, demand, cores float64, peak uint64, wall float64) {
		j.CostTable().Learn(learn.Run{Class: class, Demand: demand, Cores: cores, Peak: peak, Wall: wall}) // as finish does
	}
	rec("fyr: make test", 2, 2, 4<<30, 100)
	rec("fyr: make test", 3, 3, 2<<30, 120)
	l, ok := j.Learned("fyr: make test")
	four := float64(4 << 30)
	if !ok || l.Runs != 2 || l.Demand != 3 || l.Peak != uint64(0.9*four) {
		t.Fatalf("after two runs %+v", l)
	}
	rec("fyr: make test", 4.3, 1, 1<<30, 300) // starved (4.3×): half weight, 0.85·3 + 0.15·4.3
	if l, _ := j.Learned("fyr: make test"); l.Demand != 3.2 || l.WallP90() != 300 {
		t.Fatalf("a starved run %+v p90 %v", l, l.WallP90())
	}
	rec("fyr: make test", 1, 1, 1<<30, 100) // a light run: the high decays, 0.9·3.2
	if l, _ := j.Learned("fyr: make test"); l.Demand != 2.88 {
		t.Fatalf("a light run %+v", l)
	}
	j2 := &Jobs{KV: store}
	if l, ok := j2.Learned("fyr: make test"); !ok || l.Runs != 4 {
		t.Fatalf("not kept %+v", l)
	}
	if !j2.Reset("fyr: make test") {
		t.Fatal("reset")
	}
	if _, ok := (&Jobs{KV: store}).Learned("fyr: make test"); ok {
		t.Fatal("reset not kept")
	}
	// A waiting thread named its job: its class, else its kind.
	j.RefreshProjects([]string{"t_w", "t_x"})
	j.Saw("t_w", "yarn screenshot:diff")
	if c := j.ClassOf("t_w", "e2e"); c != "fyr: yarn screenshot:diff" {
		t.Fatalf("class of a waiter %q", c)
	}
	if c := j.ClassOf("t_x", "test"); c != "fyr: test" {
		t.Fatalf("class by kind %q", c)
	}
}

// Decision 0029 S3 with #206's lock order: ClassOf runs under the pool's lock (Admit, Backfill, Cost), so it never
// calls Project (the engine); it reads the names Tick cached outside every lock.
func TestS3ClassOfReadsCachedProjectNames(t *testing.T) {
	t.Parallel()
	calls := 0
	j := &Jobs{KV: kv{}, Project: func(id string) string { calls++; return "fyr" }}
	if c := j.ClassOf("t_a", "test"); c != "test" || calls != 0 {
		t.Fatalf("before a refresh: %q, %d calls", c, calls)
	}
	j.RefreshProjects([]string{"t_a"})
	j.Saw("t_a", "make test")
	if c := j.ClassOf("t_a", "test"); c != "fyr: make test" || calls != 1 {
		t.Fatalf("after: %q, %d calls", c, calls)
	}
}
