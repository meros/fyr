// Decision 0029 slice S1 (#185): the host's capacity and the portable signals (slowdown, memory headroom as a share,
// the memory stall level), read by the provider the host supports, and a record per slot hold. The cgroupfs and /proc
// here are plain directories.
package cgroup

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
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
