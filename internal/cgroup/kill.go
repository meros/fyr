package cgroup

import (
	"os"
	"path/filepath"
)

// KillJob kills thread's job (or its undeclared work) to free its memory
// (decision 0036 (F)): cgroup.kill on its cgroup, which
// takes every process under it, frozen or not, then process_mrelease on each
// so the memory comes back at once (Linux 5.15+). Without cgroups
// ProcStops.KillJob kills what it stopped. The freeze is cleared. It returns how
// many processes it killed; 0 when nothing was there.
func (g *JobGroups) KillJob(thread string, undeclared bool) int {
	if g == nil {
		return 0
	}
	if g.Tree == nil {
		return 0
	}
	ds := g.jobDirs(thread) // every scope of the thread (V0.restart-frozen-job)
	if undeclared {
		ds = g.udirs(thread)
	}
	killed := 0
	for _, d := range ds {
		ps := treePIDs(d)
		if len(ps) == 0 {
			continue
		}
		release := releaseMemory(ps)
		if err := put(d, "cgroup.kill", "1"); err != nil {
			release(false)
			continue
		}
		release(true)
		killed += len(ps)
	}
	if killed == 0 {
		return 0
	}
	if undeclared {
		g.ThawUndeclared(thread)
	} else {
		g.Thaw(thread)
	}
	return killed
}

// treePIDs are the processes of dir and every cgroup under it.
func treePIDs(dir string) []int {
	var out []int
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.IsDir() {
			out = append(out, Pids(filepath.Join(p, "cgroup.procs"))...)
		}
		return nil
	})
	return out
}
