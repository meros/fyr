// Decision 0029 slice S1 (#185): the host's capacity and the portable signals (slowdown, memory headroom as a share,
// the memory stall level), read by the provider the host supports, and a record per slot hold. The cgroupfs and /proc
// here are plain directories.
package hostload

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/meros/fyr/internal/jobs"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

func TestS1SignalsByProvider(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 1.00 1.00 1/10 1\n")
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   20000000 kB\n")
	write(t, filepath.Join(proc, "pressure", "memory"), memPSI(6))
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(uint64(10)<<30))
	write(t, filepath.Join(agents, "cpu.pressure"), "some avg10=55.00 avg60=0.00 avg300=0.00 total=1\nfull avg10=1.00 avg60=0.00 avg300=0.00 total=1\n")
	write(t, filepath.Join(agents, "memory.pressure"), memPSI(11))
	s := &Sampler{Tree: tr, Proc: proc, Cores: 4}
	l := s.Get()
	if l.AgentsMemoryStall != "critical" {
		t.Fatalf("the agents' own stall %q", l.AgentsMemoryStall)
	}
	if l.Provider != "cgroups" || l.Capacity == nil || l.Capacity.Memory != 13<<30 {
		t.Fatalf("provider and capacity %+v %+v", l.Provider, l.Capacity)
	}
	// 13 GB may be used, 10 GB are: 3/13 left (MemAvailable is larger).
	if l.Headroom == nil || fmt.Sprintf("%.3f", *l.Headroom) != fmt.Sprintf("%.3f", 3.0/13) {
		t.Fatalf("headroom %v", l.Headroom)
	}
	if l.MemoryStall != "elevated" || l.MemoryPressure == nil || *l.MemoryPressure != 6 {
		t.Fatalf("stall %q %v", l.MemoryStall, l.MemoryPressure)
	}
	if l.AgentsPressure == nil || *l.AgentsPressure != 55 {
		t.Fatalf("agents pressure %v", l.AgentsPressure)
	}

	// Linux without cgroups: /proc only; the headroom is MemAvailable over 80 % of the RAM.
	write(t, filepath.Join(proc, "pressure", "memory"), memPSI(12))
	l = (&Sampler{Proc: proc, Cores: 4}).Get()
	if l.Provider != "proc" || l.MemoryStall != "critical" || l.Headroom == nil || fmt.Sprintf("%.3f", *l.Headroom) != fmt.Sprintf("%.3f", 20.0/(0.8*32)) {
		t.Fatalf("proc provider %+v %q %v", l.Provider, l.MemoryStall, l.Headroom)
	}
	// No /proc: macOS reads sysctl (host_darwin_test.go); any other host has no signals at all.
	if runtime.GOOS == "darwin" {
		return
	}
	l = (&Sampler{Proc: t.TempDir(), Cores: 4}).Get()
	if l.Provider != "" || l.Capacity != nil || l.Headroom != nil || l.MemoryStall != "" || l.Slowdown != nil {
		t.Fatalf("no provider %+v", l)
	}
}

func TestS1ASlotHoldLeavesAJobRecord(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	td := threadOf(tr, "t_a")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 1.00 1.00 1/10 1\n")
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   20000000 kB\n")
	cg := func(usec, stall int, mem uint64) {
		write(t, filepath.Join(td, "cpu.stat"), fmt.Sprintf("usage_usec %d\n", usec))
		write(t, filepath.Join(td, "cpu.pressure"), fmt.Sprintf("some avg10=0.00 avg60=0.00 avg300=0.00 total=%d\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n", stall))
		write(t, filepath.Join(td, "memory.current"), fmt.Sprint(mem))
	}
	cg(1_000_000, 0, 1<<30)
	write(t, filepath.Join(td, "memory.peak"), fmt.Sprint(1<<30))
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	pool := slots.New(2)
	pool.Now = func() time.Time { return now }
	store := kv{}
	j := &jobs.Jobs{KV: store, Project: func(id string) string { return map[string]string{"t_a": "fyr"}[id] }, Now: func() time.Time { return now }}
	s := &Sampler{Tree: tr, Proc: proc, Cores: 4, Slots: pool, Jobs: j, Now: func() time.Time { return now }}

	pool.Acquire("t_a", resource.Test)
	s.Tick()                  // the grant: the baseline
	j.Saw("t_a", "make test") // the gate hook's class of "cd /x && make test 2>&1 | tail -20"
	// 60 s: 120 core-seconds (2 cores), stalled half the time, the peak 3 GB.
	now = now.Add(30 * time.Second)
	cg(61_000_000, 15_000_000, 2<<30)
	s.Tick()
	if l := s.Get(); len(l.Threads) != 1 || l.Threads[0].Job != "make test" {
		t.Fatalf("the live job %+v", l.Threads)
	}
	now = now.Add(30 * time.Second)
	cg(121_000_000, 30_000_000, 2<<30)
	write(t, filepath.Join(td, "memory.peak"), fmt.Sprint(3<<30))
	s.Tick()
	pool.Release("t_a")
	now = now.Add(5 * time.Second)
	s.Tick() // the end

	recs := j.Records()
	if len(recs) != 1 {
		t.Fatalf("records %+v", recs)
	}
	r := recs[0]
	if r.Class != "fyr: make test" || r.Thread != "t_a" || r.Kind != resource.Test || r.Wall != 60 {
		t.Fatalf("record %+v", r)
	}
	if r.CoreSeconds != 120 || r.Cores != 2 || r.Demand != 4 || r.Peak != 2<<30 {
		t.Fatalf("measures %+v", r)
	}
	if store["slot-jobs"] == "" {
		t.Fatal("not kept in the store")
	}
	// A new tracker reads the kept records; the load lists the class.
	j2 := &jobs.Jobs{KV: store}
	l := (&Sampler{Proc: proc, Cores: 4, Jobs: j2}).Get()
	if len(l.Jobs) != 1 || l.Jobs[0].Class != "fyr: make test" || l.Jobs[0].Runs != 1 || l.Jobs[0].Demand != 4 {
		t.Fatalf("classes %+v", l.Jobs)
	}
	_ = os.Remove
}

func TestS1AHoldWithoutAMatchedCommandIsNamedByItsKind(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	td := threadOf(tr, "t_b")
	write(t, filepath.Join(td, "cpu.stat"), "usage_usec 0\n")
	write(t, filepath.Join(td, "memory.current"), "0\n")
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	pool := slots.New(2)
	pool.Now = func() time.Time { return now }
	j := &jobs.Jobs{KV: kv{}, Now: func() time.Time { return now }}
	s := &Sampler{Tree: tr, Proc: t.TempDir(), Cores: 4, Slots: pool, Jobs: j, Now: func() time.Time { return now }}
	pool.Acquire("t_b", resource.E2E)
	s.Tick()
	now = now.Add(10 * time.Second)
	s.Tick()
	pool.Release("t_b")
	now = now.Add(5 * time.Second)
	s.Tick()
	if r := j.Records(); len(r) != 1 || r[0].Class != "e2e" {
		t.Fatalf("%+v", r)
	}
}

// #174: a hold is active at its grant, at each heavy command and at each reading above its baseline; an idle hold
// keeps its last active time.
func TestH174HoldActivity(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	td := threadOf(tr, "t_a")
	usec := 0
	stat := func() { write(t, filepath.Join(td, "cpu.stat"), fmt.Sprintf("usage_usec %d\n", usec)) }
	stat()
	write(t, filepath.Join(td, "memory.current"), "0\n")
	t0 := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	now := t0
	pool := slots.New(2)
	pool.Now = func() time.Time { return now }
	j := &jobs.Jobs{KV: kv{}, Now: func() time.Time { return now }}
	s := &Sampler{Tree: tr, Proc: t.TempDir(), Cores: 4, Slots: pool, Jobs: j, Now: func() time.Time { return now }}
	if _, ok := j.Active("t_a"); ok {
		t.Fatal("active without a hold")
	}
	pool.Acquire("t_a", resource.Test)
	s.Tick()
	if at, ok := j.Active("t_a"); !ok || !at.Equal(t0) {
		t.Fatalf("at the grant %v %v", at, ok)
	}
	now = t0.Add(10 * time.Second) // 1 core for 10 s: busy
	usec += 10_000_000
	stat()
	s.Tick()
	now = t0.Add(5 * time.Minute) // idle since
	s.Tick()
	if at, _ := j.Active("t_a"); !at.Equal(t0.Add(10 * time.Second)) {
		t.Fatalf("after a busy then an idle reading %v", at)
	}
	j.Saw("t_a", "make test")
	if at, _ := j.Active("t_a"); !at.Equal(now) {
		t.Fatalf("after a heavy command %v", at)
	}
}

// Hotfix (V0.146 (2)): page cache is not used memory. agents/memory.current fills to memory.high with cache the
// kernel drops first (inactive_file); the headroom counts the working set (current − inactive_file), as Kubernetes
// does. Live on 17 Nov: 9215 of 9216 MiB "used", 5456 MiB of it inactive_file, and every heavy job held.
func TestHeadroomCountsTheWorkingSetNotTheCache(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	agents := filepath.Join(o.FS, unit, "agents")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 1.00 1.00 1/10 1\n")
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:   14000000 kB\n")
	write(t, filepath.Join(agents, "memory.high"), fmt.Sprint(uint64(9216)<<20))
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(uint64(9215)<<20))
	write(t, filepath.Join(agents, "memory.stat"), fmt.Sprintf("anon %d\nfile %d\ninactive_file %d\nactive_file %d\n", uint64(940)<<20, uint64(6879)<<20, uint64(5456)<<20, uint64(1422)<<20))
	l := (&Sampler{Tree: tr, Proc: proc, Cores: 4}).Get()
	want := float64(9216-(9215-5456)) / 9216
	if l.Headroom == nil || fmt.Sprintf("%.3f", *l.Headroom) != fmt.Sprintf("%.3f", want) {
		t.Fatalf("headroom %v, want %.3f", l.Headroom, want)
	}
}
