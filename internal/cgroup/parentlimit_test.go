// V0.parent-memory-limit: a host service sets memory.high on fyr.slice, the
// parent of the agents' slice and of the builds' fyr-batch.slice, lower while
// the screen is in use and higher while it is locked. The agents' capacity,
// their job limits and the cache reclaim follow the smaller of it and the
// agents' own limit, read on each sample.
package cgroup

import (
	"fmt"
	"path/filepath"
	"testing"
)

const pgb = uint64(1) << 30

// parentTree is the scope layout's slices as plain directories:
// fyr.slice/{fyr-agents.slice,fyr-batch.slice} under the mount.
func parentTree(t *testing.T) (tr *Tree, fs, parent, agents, batch string) {
	t.Helper()
	fs = filepath.Join(t.TempDir(), "cgroup")
	parent = filepath.Join(fs, "fyr.slice")
	agents = filepath.Join(parent, "fyr-agents.slice")
	batch = filepath.Join(parent, "fyr-batch.slice")
	write(t, filepath.Join(fs, "memory.high"), "1") // the mount itself is never read
	write(t, filepath.Join(agents, "memory.high"), fmt.Sprint(18*pgb))
	write(t, filepath.Join(agents, "memory.max"), fmt.Sprint(20*pgb))
	write(t, filepath.Join(parent, "memory.high"), "max")
	write(t, filepath.Join(batch, "memory.current"), "0")
	return &Tree{agents: agents, fs: fs, Logf: func(string, ...any) {}}, fs, parent, agents, batch
}

func TestParentLimitBindsWhenSmallerAndIsReadLive(t *testing.T) {
	t.Parallel()
	tr, _, parent, agents, _ := parentTree(t)
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:    8000000 kB\n")

	if l := tr.MemoryLimit(); l.Bytes != 18*pgb || l.Parent || l.Dir != agents {
		t.Fatalf("parent at max: %+v, want the agents' own 18 GB", l)
	}
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(16*pgb)) // screen in use
	if l := tr.MemoryLimit(); l.Bytes != 16*pgb || !l.Parent || l.Dir != parent {
		t.Fatalf("parent at 16 GB: %+v, want fyr.slice's 16 GB", l)
	}
	if c := Capacity(tr, proc, 8, MemoryShare); c.Memory != 16*pgb {
		t.Fatalf("capacity %d, want 16 GB", c.Memory)
	}
	if b := tr.memoryBudget(); b != 16*pgb {
		t.Fatalf("thread budget %d, want 16 GB", b)
	}
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(22*pgb)) // locked: above the agents' own
	if c := Capacity(tr, proc, 8, MemoryShare); c.Memory != 18*pgb {
		t.Fatalf("parent at 22 GB: capacity %d, want the agents' own 18 GB", c.Memory)
	}
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(18*pgb)) // a tie: the agents' own binds
	if l := tr.MemoryLimit(); l.Parent {
		t.Fatalf("tie: %+v, want the agents' own", l)
	}
}

func TestParentLimitWithoutAnyLimitKeepsTheRAMShare(t *testing.T) {
	t.Parallel()
	tr, _, _, agents, _ := parentTree(t)
	write(t, filepath.Join(agents, "memory.high"), "max")
	write(t, filepath.Join(agents, "memory.max"), "max")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal:       32000000 kB\nMemAvailable:    8000000 kB\n")
	if l := tr.MemoryLimit(); l.Bytes != 0 {
		t.Fatalf("no limit anywhere: %+v", l)
	}
	if c := Capacity(tr, proc, 8, MemoryShare); c.Memory != uint64(0.8*32000000*1024) {
		t.Fatalf("capacity %d, want 80 %% of the RAM", c.Memory)
	}
}

func TestParentLimitJobBudgetCountsTheSiblings(t *testing.T) {
	t.Parallel()
	tr, _, parent, agents, _ := parentTree(t)
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(4*pgb))
	write(t, filepath.Join(parent, "memory.current"), fmt.Sprint(14*pgb)) // 10 GB of nix builds beside
	g := &JobGroups{Tree: tr, Proc: t.TempDir(), Cores: 4}
	if budget, used, _, _ := g.agentsNow(); budget != 18*pgb || used != 4*pgb {
		t.Fatalf("parent at max: budget %d used %d, want the agents' own", budget, used)
	}
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(16*pgb))
	if budget, used, _, _ := g.agentsNow(); budget != 16*pgb || used != 14*pgb {
		t.Fatalf("parent at 16 GB: budget %d used %d, want 16 GB and the parent's 14 GB", budget, used)
	}
}

func TestParentLimitCacheReclaimFollowsIt(t *testing.T) {
	t.Parallel()
	tr, _, parent, agents, _ := parentTree(t)
	write(t, filepath.Join(agents, "memory.current"), fmt.Sprint(12*pgb))
	write(t, filepath.Join(agents, "memory.reclaim"), "")
	write(t, filepath.Join(parent, "memory.current"), fmt.Sprint(15*pgb)) // 3 GB of builds
	want := func(tr *Tree) uint64 { w, _, _ := tr.cacheReclaimWant(); return w }
	if want(tr) != 0 {
		t.Fatal("12 of 18 GB with the parent at max: no reclaim")
	}
	write(t, filepath.Join(parent, "memory.high"), fmt.Sprint(16*pgb))
	// 15 GB of 16 is past 90 %: down to 80 %, 12.8 GB, so 2.2 GB.
	high := 16 * pgb
	if got, exp := want(tr), 15*pgb-uint64(float64(high)*CacheReclaimTo); got != exp {
		t.Fatalf("reclaim %d, want %d", got, exp)
	}
}

func TestParentLimitSetupReadsUpToTheMount(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	write(t, filepath.Join(o.FS, "system.slice", "memory.high"), fmt.Sprint(10*pgb))
	if l := tr.MemoryLimit(); l.Bytes != 10*pgb || l.Dir != filepath.Join(o.FS, "system.slice") {
		t.Fatalf("%+v, want system.slice's 10 GB below agents/'s 13G", l)
	}
}
