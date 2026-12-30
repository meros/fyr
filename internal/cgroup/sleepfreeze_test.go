package cgroup

// The sleep hold (V0.sleep-hold) freezes each thread's job/ and undeclared/
// that hold processes, never cli/; it thaws them one at a time; it keeps the
// guard's and the owner's freezes; and a fyrd that stops ends it.

import (
	"path/filepath"
	"testing"
)

func sleepTree(t *testing.T) (*JobGroups, string, string) {
	t.Helper()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	a := threadOf(tr, "t_a")
	write(t, filepath.Join(a, CLIDir, "cgroup.procs"), "10\n")
	write(t, filepath.Join(a, CLIDir, "cgroup.freeze"), "0\n")
	write(t, filepath.Join(a, JobDir, "cgroup.procs"), "20\n")
	write(t, filepath.Join(a, JobDir, "cgroup.events"), "populated 1\nfrozen 0\n")
	write(t, filepath.Join(a, JobDir, "cgroup.freeze"), "0\n")
	b := threadOf(tr, "t_b")
	write(t, filepath.Join(b, CLIDir, "cgroup.procs"), "30\n")
	write(t, filepath.Join(b, JobDir, "cgroup.events"), "populated 0\nfrozen 0\n") // its job ended
	write(t, filepath.Join(b, JobDir, "cgroup.freeze"), "0\n")
	write(t, filepath.Join(b, undeclaredDir, "cgroup.procs"), "40\n")
	write(t, filepath.Join(b, undeclaredDir, "cgroup.events"), "populated 1\nfrozen 0\n")
	write(t, filepath.Join(b, undeclaredDir, "cgroup.freeze"), "0\n")
	return &JobGroups{Tree: tr}, a, b
}

func TestSleepFreezesHeavyWorkNotTheCLIs(t *testing.T) {
	t.Parallel()
	g, a, b := sleepTree(t)
	leaves := g.FreezeForSleep()
	want := []SleepLeaf{{"t_a", filepath.Join(a, JobDir)}, {"t_b", filepath.Join(b, undeclaredDir)}}
	if len(leaves) != len(want) || leaves[0] != want[0] || leaves[1] != want[1] {
		t.Fatalf("leaves %+v, want %+v", leaves, want)
	}
	for d, v := range map[string]string{
		filepath.Join(a, CLIDir):        "0",
		filepath.Join(a, JobDir):        "1",
		filepath.Join(b, JobDir):        "0", // no process in it: nothing to hold
		filepath.Join(b, undeclaredDir): "1",
	} {
		if got := read(t, filepath.Join(d, "cgroup.freeze")); got != v {
			t.Errorf("%s: freeze %q, want %q", d, got, v)
		}
	}
	if g.moving() {
		t.Fatal("the guard may move processes while the hold keeps leaves frozen")
	}
	if !g.ThawForSleep(leaves[0].Dir) {
		t.Fatal("first thaw did nothing")
	}
	if got := read(t, filepath.Join(a, JobDir, "cgroup.freeze")); got != "0" {
		t.Fatalf("t_a's job still frozen: %q", got)
	}
	if got := read(t, filepath.Join(b, undeclaredDir, "cgroup.freeze")); got != "1" {
		t.Fatal("the second leaf thawed with the first")
	}
	if l := g.SleepLeaves(); len(l) != 1 || l[0] != want[1] {
		t.Fatalf("left %+v", l)
	}
	if n := g.EndSleep(); n != 1 {
		t.Fatalf("end thawed %d, want 1", n)
	}
	if !g.moving() {
		t.Fatal("moves still held after the hold ended")
	}
}

func TestSleepKeepsTheGuardsAndTheOwnersFreezes(t *testing.T) {
	t.Parallel()
	g, a, b := sleepTree(t)
	job := filepath.Join(a, JobDir)
	write(t, filepath.Join(job, "cgroup.freeze"), "1\n") // the guard holds t_a's job
	g.FreezeForSleep()
	if g.ThawForSleep(job) {
		t.Fatal("the sleep thaw let the guard's frozen job run")
	}
	if got := read(t, filepath.Join(job, "cgroup.freeze")); got != "1" {
		t.Fatalf("guard's job: %q", got)
	}

	// The owner freezes all work during the hold; the hold's end keeps it.
	g.FreezeAll()
	und := filepath.Join(b, undeclaredDir)
	g.EndSleep()
	if got := read(t, filepath.Join(und, "cgroup.freeze")); got != "1" {
		t.Fatalf("the hold's end thawed the owner's frozen work: %q", got)
	}
	g.ThawAll()
	if got := read(t, filepath.Join(und, "cgroup.freeze")); got != "0" {
		t.Fatalf("owner's thaw: %q", got)
	}
}

func TestShutdownEndsTheSleepHold(t *testing.T) {
	t.Parallel()
	g, a, b := sleepTree(t)
	g.FreezeForSleep()
	g.ThawAtShutdown()
	for _, d := range []string{filepath.Join(a, JobDir), filepath.Join(b, undeclaredDir)} {
		if got := read(t, filepath.Join(d, "cgroup.freeze")); got != "0" {
			t.Errorf("%s left frozen at shutdown: %q", d, got)
		}
	}
}

// A leaf whose work ended while held (killed, its thread gone) is let go.
func TestSleepLeavesDropEndedWork(t *testing.T) {
	t.Parallel()
	g, a, _ := sleepTree(t)
	g.FreezeForSleep()
	write(t, filepath.Join(a, JobDir, "cgroup.events"), "populated 0\nfrozen 1\n")
	if l := g.SleepLeaves(); len(l) != 1 || l[0].Thread != "t_b" {
		t.Fatalf("left %+v, want t_b's only", l)
	}
}
