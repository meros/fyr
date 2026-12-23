package cgroup

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Holds says pid is in thread's job cgroup or its undeclared-work cgroup (or
// a part under it): what the guard would freeze. Decision 0036 (D): the guard
// never freezes a service, so a thread whose job or undeclared work holds one
// of its services is passed over.
func (g *JobGroups) Holds(thread string, pid int) bool {
	if g == nil || g.Tree == nil || pid <= 0 {
		return false
	}
	want := strconv.Itoa(pid)
	for _, root := range append(g.jobDirs(thread), g.udirs(thread)...) {
		found := false
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || found || !d.IsDir() {
				return nil
			}
			b, _ := os.ReadFile(filepath.Join(p, "cgroup.procs"))
			for _, f := range strings.Fields(string(b)) {
				if f == want {
					found = true
					return filepath.SkipAll
				}
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

// JobProcs are the processes in thread's job cgroup and the cgroups under
// it, each with its command line and anonymous memory (RSS less shared): what
// the guard reads to tell a nix client, whose builds run under nix-daemon,
// from work that holds its own memory. Nil without a tree.
func (g *JobGroups) JobProcs(thread string) []Unit {
	if g == nil || g.Tree == nil {
		return nil
	}
	var out []Unit
	for _, root := range g.jobDirs(thread) {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			for _, pid := range Pids(filepath.Join(p, "cgroup.procs")) {
				out = append(out, Unit{PID: pid, Cmdline: g.cmdline(pid), RSS: g.anonRSS([]int{pid})})
			}
			return nil
		})
	}
	return out
}
