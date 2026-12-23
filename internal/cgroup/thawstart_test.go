// work a guard froze stays frozen when fyrd restarts, and
// the new fyrd remembers none of it; at start every frozen job/, undeclared/
// and undeclared/u*/ under a thread's cgroup is thawed. Release removes
// undeclared/ as it removes job/. The cgroupfs is plain directories here.
package cgroup

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestThawAtStartThawsWhatTheLastFyrdLeftFrozen(t *testing.T) {
	t.Parallel()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	write(t, filepath.Join(td, CLIDir, "cgroup.procs"), "10\n")
	frozen := []string{JobDir, undeclaredDir, filepath.Join(undeclaredDir, "u123")}
	for _, d := range frozen {
		write(t, filepath.Join(td, d, "cgroup.procs"), "20\n")
		write(t, filepath.Join(td, d, "cgroup.freeze"), "1\n")
	}
	ob := threadOf(tr, "t_b") // a thread whose job runs: nothing to thaw, nothing logged
	write(t, filepath.Join(ob, JobDir, "cgroup.freeze"), "0\n")

	g := &JobGroups{Tree: tr}
	g.ThawLeftFrozen()
	for _, d := range frozen {
		if got := read(t, filepath.Join(td, d, "cgroup.freeze")); got != "0" {
			t.Errorf("%s still frozen: %q", d, got)
		}
	}
	var thawed []string
	for _, s := range l.lines {
		if strings.HasPrefix(s, "guard: thawed") {
			thawed = append(thawed, s)
		}
	}
	if len(thawed) != 3 || !strings.Contains(strings.Join(thawed, "\n"), `thread=t_a`) || !strings.Contains(thawed[0], `reason="left frozen by the last fyrd"`) {
		t.Fatalf("one line per thaw: %q", thawed)
	}
}

// The scope layout: a thread's scope and a thread an older fyrd started in
// the legacy agents/ both get thawed.
func TestThawAtStartScopeAndLegacy(t *testing.T) {
	t.Parallel()
	o, l, _ := scopeFS(t, true)
	o.ScopeProbe = func(prefix []string) (string, string, error) {
		return "/" + slice + "/" + scopePrefix + "probe-" + strconv.Itoa(o.PID) + scopeSuffix, "0", nil
	}
	old := Setup(Options{Budget: o.Budget, FS: o.FS, Self: o.Self, PID: o.PID, Probe: o.Probe, Logf: l.logf})
	legacyDir := filepath.Dir(old.Thread("t_old"))
	write(t, filepath.Join(legacyDir, CLIDir, "cgroup.procs"), "100\n")
	write(t, filepath.Join(legacyDir, undeclaredDir, "cgroup.freeze"), "1\n")
	o.Self = filepath.Join(t.TempDir(), "self")
	write(t, o.Self, "0::/"+unit+"/server\n")
	tr := Setup(o)
	if tr == nil || tr.Layout() != LayoutScope {
		t.Fatalf("tree %+v: %v", tr, l.lines)
	}
	scope := filepath.Join(o.FS, slice, "fyr-agent-t_new.scope")
	write(t, filepath.Join(scope, CLIDir, "cgroup.procs"), "200\n")
	write(t, filepath.Join(scope, JobDir, "cgroup.freeze"), "1\n")

	(&JobGroups{Tree: tr}).ThawLeftFrozen()
	for _, f := range []string{filepath.Join(legacyDir, undeclaredDir, "cgroup.freeze"), filepath.Join(scope, JobDir, "cgroup.freeze")} {
		if got := read(t, f); got != "0" {
			t.Errorf("%s: %q", f, got)
		}
	}
}

func TestReleaseRemovesUndeclared(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	write(t, filepath.Join(td, undeclaredDir, "u123", "cgroup.freeze"), "0\n")
	write(t, filepath.Join(td, undeclaredDir, "cgroup.freeze"), "0\n")
	tr.Release("t_a")
	// The kernel refuses to remove a cgroup with a child: u123/ goes first, then undeclared/.
	if _, err := os.Stat(filepath.Join(td, undeclaredDir)); !os.IsNotExist(err) {
		t.Fatal("undeclared/ was not removed")
	}
}

func TestThawAtShutdownThawsGuardFreezesAndPreservesFreezeAll(t *testing.T) {
	t.Parallel()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	write(t, filepath.Join(td, CLIDir, "cgroup.procs"), "10\n")
	write(t, filepath.Join(td, JobDir, "cgroup.freeze"), "1\n")
	write(t, filepath.Join(td, undeclaredDir, "cgroup.freeze"), "1\n")

	g := &JobGroups{Tree: tr}
	// When owner FreezeAll is NOT active, clean shutdown thaws guard-frozen leaves.
	g.ThawAtShutdown()
	for _, d := range []string{JobDir, undeclaredDir} {
		if got := read(t, filepath.Join(td, d, "cgroup.freeze")); got != "0" {
			t.Errorf("shutdown without FreezeAll: %s still frozen (%q)", d, got)
		}
	}
	if !strings.Contains(strings.Join(l.lines, "\n"), `reason="fyrd shutting down"`) {
		t.Fatalf("expected shutdown thaw log, got %q", l.lines)
	}

	// When owner FreezeAll IS active, clean shutdown leaves everything frozen across restarts.
	g.FreezeAll()
	if !g.AllFrozen() {
		t.Fatal("expected AllFrozen to be true")
	}
	g.ThawAtShutdown()
	for _, d := range []string{CLIDir, JobDir, undeclaredDir} {
		if got := read(t, filepath.Join(td, d, "cgroup.freeze")); got != "1" {
			t.Errorf("shutdown with FreezeAll: %s thawed (%q), want 1", d, got)
		}
	}
}

// an older fyrd capped job/ and undeclared/ with a cpu.max that the new
// one no longer writes and does not size again until a new command moves in;
// at start every capped job/, undeclared/ and undeclared/u*/ is lifted to max
// (V0.lift-left-cpu-caps). One already at max is left alone and not logged.
func TestLiftAtStartLiftsTheCPUCapsAnOlderFyrdLeft(t *testing.T) {
	t.Parallel()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	write(t, filepath.Join(td, CLIDir, "cgroup.procs"), "10\n")
	capped := []string{JobDir, undeclaredDir, filepath.Join(undeclaredDir, "u123")}
	for _, d := range capped {
		write(t, filepath.Join(td, d, "cpu.max"), "200000 100000\n")
	}
	ob := threadOf(tr, "t_b")
	write(t, filepath.Join(ob, JobDir, "cpu.max"), "max 100000\n")

	(&JobGroups{Tree: tr}).LiftLeftCPUCaps()
	for _, d := range capped {
		if got := read(t, filepath.Join(td, d, "cpu.max")); got != "max" {
			t.Errorf("%s still capped: %q", d, got)
		}
	}
	if got := read(t, filepath.Join(ob, JobDir, "cpu.max")); got != "max 100000" {
		t.Errorf("an uncapped job/ was written: %q", got)
	}
	var lifted []string
	for _, s := range l.lines {
		if strings.HasPrefix(s, "guard: job limit lifted") {
			lifted = append(lifted, s)
		}
	}
	if len(lifted) != 3 || !strings.Contains(lifted[0], "thread=t_a") || !strings.Contains(lifted[0], "was=2cores") {
		t.Fatalf("one line per lift: %q", lifted)
	}
}
