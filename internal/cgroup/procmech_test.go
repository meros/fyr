package cgroup

// V0.guard-finish: the process table's Mechanism, on its own type, serves the
// guard on a host without cgroups (macOS, Linux without the tree). These tests
// read a fixed `ps` and record the signals: no cgroup, no real process.

import (
	"testing"
)

// A nil ProcStops (a host with the cgroup tree) stops nothing.
func TestProcStopsNilDoesNothing(t *testing.T) {
	t.Parallel()
	var p *ProcStops
	p.Seen("t_a", "make")
	p.Tick([]string{"t_a"})
	p.EndUndeclared("t_a")
	p.ResumeStopped()
	if p.Freeze("t_a") || p.FreezeUndeclared("t_a", []Root{{PID: 20}}) || p.Frozen("t_a") || p.JobEmpty("t_a") || p.UndeclaredEmpty("t_a") || p.KillJob("t_a", false) != 0 {
		t.Fatal("a nil ProcStops did something")
	}
	p.Thaw("t_a")
	p.ThawUndeclared("t_a")
}
