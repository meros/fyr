package cgroup

// V0.freeze-all: the owner's freeze of all work holds every thread's leaves
// (its CLI included) frozen, a guard thaw meanwhile does not let them run,
// and the owner's thaw leaves frozen what the guard holds. The cgroupfs is
// plain directories here; the process table is a fixed `ps`.

import (
	"fmt"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFreezeAllFreezesEveryLeafAndKeepsTheGuardsFreezes(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	a := threadOf(tr, "t_a")
	write(t, filepath.Join(a, CLIDir, "cgroup.procs"), "10\n")
	write(t, filepath.Join(a, jobDir, "cgroup.procs"), "20\n")
	write(t, filepath.Join(a, jobDir, "cgroup.freeze"), "0\n")
	b := threadOf(tr, "t_b")
	write(t, filepath.Join(b, CLIDir, "cgroup.procs"), "30\n")
	write(t, filepath.Join(b, undeclaredDir, "cgroup.procs"), "40\n")
	write(t, filepath.Join(b, undeclaredDir, "cgroup.freeze"), "1\n") // the guard holds it
	g := &JobGroups{Tree: tr}

	if n := g.FreezeAll(); n != 4 || !g.AllFrozen() {
		t.Fatalf("froze %d, all %t", n, g.AllFrozen())
	}
	for _, d := range []string{filepath.Join(a, CLIDir), filepath.Join(a, jobDir), filepath.Join(b, CLIDir), filepath.Join(b, undeclaredDir)} {
		if got := read(t, filepath.Join(d, "cgroup.freeze")); got != "1" {
			t.Fatalf("%s not frozen: %q", d, got)
		}
	}
	if n := g.FreezeAll(); n != 0 {
		t.Fatalf("a second freeze froze %d again", n)
	}
	// The guard thaws t_a's job meanwhile: it stays frozen.
	g.Thaw("t_a")
	if got := read(t, filepath.Join(a, jobDir, "cgroup.freeze")); got != "1" {
		t.Fatalf("a guard thaw let the owner's frozen job run: %q", got)
	}
	// The guard freezes t_a's job again, then thaws t_b's undeclared work.
	g.Freeze("t_a")
	g.ThawUndeclared("t_b")
	if got := read(t, filepath.Join(b, undeclaredDir, "cgroup.freeze")); got != "1" {
		t.Fatalf("a guard thaw let the owner's frozen work run: %q", got)
	}

	if n := g.ThawAll(); n != 3 || g.AllFrozen() {
		t.Fatalf("thawed %d, all %t", n, g.AllFrozen())
	}
	want := map[string]string{
		filepath.Join(a, CLIDir):        "0",
		filepath.Join(a, jobDir):        "1", // the guard froze it last
		filepath.Join(b, CLIDir):        "0",
		filepath.Join(b, undeclaredDir): "0", // the guard thawed it meanwhile
	}
	for d, v := range want {
		if got := read(t, filepath.Join(d, "cgroup.freeze")); got != v {
			t.Errorf("%s: freeze %q, want %q", d, got, v)
		}
	}
	// After the thaw the guard writes as before.
	g.Thaw("t_a")
	if got := read(t, filepath.Join(a, jobDir, "cgroup.freeze")); got != "0" {
		t.Fatalf("the guard's thaw after the owner's: %q", got)
	}
}

// No process moves between a thread's leaves while the freeze holds: a
// process moved into a leaf that is not frozen would run.
func TestFreezeAllHoldsTheGuardsMoves(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	a := threadOf(tr, "t_a")
	write(t, filepath.Join(a, CLIDir, "cgroup.procs"), "10\n")
	g := &JobGroups{Tree: tr}
	g.FreezeAll()
	if g.FreezeUndeclared("t_a", []Root{{PID: 10}}) {
		t.Fatal("undeclared work moved during the freeze")
	}
	if g.RotateUndeclared("t_a", []Unit{{PID: 10}}, 10) {
		t.Fatal("a rotation ran during the freeze")
	}
	g.Sync("t_a", "make test")
	if g.Has("t_a") {
		t.Fatal("a job cgroup was made during the freeze")
	}
}

func TestProcStopsFreezeAllStopsTheCLIAndKeepsTheGuardsStops(t *testing.T) {
	t.Parallel()
	out := psRow(10, 1, 1, 600, 1, "claude") + psRow(20, 10, 1, 9, 1, "make test") + psRow(21, 20, 1, 8, 1, "go test")
	var sent []sentSignal
	p := stopGroups(&out, &memKV{}, &sent)
	p.Tick([]string{"t_a"})
	p.Seen("t_a", "make test")
	if !p.Freeze("t_a") { // the guard stops the job first
		t.Fatal("the guard's stop")
	}
	sent = nil
	if n := p.FreezeAll(); n != 1 || !p.AllFrozen() {
		t.Fatalf("froze %d", n)
	}
	if fmt.Sprint(sent) != fmt.Sprint([]sentSignal{{10, syscall.SIGSTOP}, {20, syscall.SIGSTOP}, {21, syscall.SIGSTOP}}) {
		t.Fatalf("the CLI first, then its tree: %v", sent)
	}
	// A rotation does nothing meanwhile.
	if p.RotateUndeclared("t_a", []Unit{{PID: 20}}, 20) {
		t.Fatal("a rotation ran during the freeze")
	}
	sent = nil
	p.ThawAll()
	if fmt.Sprint(sent) != fmt.Sprint([]sentSignal{{10, syscall.SIGCONT}}) {
		t.Fatalf("only the CLI resumes; the guard holds its job: %v", sent)
	}
	sent = nil
	p.Thaw("t_a")
	if len(sent) != 2 {
		t.Fatalf("the guard's thaw after the owner's: %v", sent)
	}
}

// A guard thaw during the owner's freeze resumes nothing.
func TestProcStopsGuardThawDuringFreezeAll(t *testing.T) {
	t.Parallel()
	out := psRow(10, 1, 1, 600, 1, "claude") + psRow(20, 10, 1, 9, 1, "make test")
	var sent []sentSignal
	p := stopGroups(&out, &memKV{}, &sent)
	p.Tick([]string{"t_a"})
	p.Seen("t_a", "make test")
	p.Freeze("t_a")
	p.FreezeAll()
	sent = nil
	p.Thaw("t_a")
	if len(sent) != 0 {
		t.Fatalf("a guard thaw resumed the owner's frozen work: %v", sent)
	}
	p.ThawAll()
	if fmt.Sprint(sent) != fmt.Sprint([]sentSignal{{10, syscall.SIGCONT}, {20, syscall.SIGCONT}}) {
		t.Fatalf("the owner's thaw: %v", sent)
	}
}
