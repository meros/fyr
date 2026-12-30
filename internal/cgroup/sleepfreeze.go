package cgroup

// The sleep hold (V0.sleep-hold): before the host sleeps, fyrd freezes every
// thread's heavy work, its job/ and its undeclared/ (with the parts under
// it), so that after the wake the work does not all go on at once. The
// agents' CLIs (cli/) run on: they only wait for their commands, and a
// frozen CLI would lose its connections. The engine thaws the leaves one by
// one (internal/sleephold); the guard's own freezes are kept as with the
// owner's freeze.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SleepLeaf is a leaf the sleep hold keeps frozen.
type SleepLeaf struct {
	Thread string `json:"thread"`
	Dir    string `json:"dir"`
}

// FreezeForSleep freezes every thread's heavy work that has processes, and
// returns every leaf the hold keeps (sorted by thread, job/ first). It is
// idempotent: a second call freezes what started since.
func (g *JobGroups) FreezeForSleep() []SleepLeaf {
	if g == nil || g.Tree == nil {
		return nil
	}
	n := 0
	for _, c := range g.Tree.ThreadCgroups() {
		if c.Name == DeployDir || c.Name == "probe" {
			continue
		}
		for _, d := range []string{filepath.Join(c.Dir, JobDir), filepath.Join(c.Dir, undeclaredDir)} {
			if !populated(d) {
				continue
			}
			ok, err := g.freezeFor(holdSleep, d)
			if err != nil {
				g.Tree.Logf("sleep-hold: freeze %s/ thread=%s failed: %v", filepath.Base(d), c.Name, err)
				continue
			}
			if ok {
				n++
			}
		}
	}
	if n > 0 {
		g.Tree.Logf("sleep-hold: froze %d cgroups before the sleep", n)
	}
	return g.SleepLeaves()
}

// SleepLeaves is what the sleep hold keeps. A leaf whose work ended (it has
// no process left, or is gone) is let go here.
func (g *JobGroups) SleepLeaves() []SleepLeaf {
	if g == nil || g.Tree == nil {
		return nil
	}
	g.mu.Lock()
	var dirs []string
	for d := range g.holds[holdSleep] {
		dirs = append(dirs, d)
	}
	g.mu.Unlock()
	var out []SleepLeaf
	for _, d := range dirs {
		if !populated(d) {
			g.releaseFor(holdSleep, d)
			continue
		}
		out = append(out, SleepLeaf{Thread: g.threadOf(d), Dir: d})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Thread != out[j].Thread {
			return out[i].Thread < out[j].Thread
		}
		return filepath.Base(out[i].Dir) == JobDir && filepath.Base(out[j].Dir) != JobDir
	})
	return out
}

// ThawForSleep lets the sleep hold's freeze of dir go. A leaf the guard or
// the owner's freeze keeps stays frozen; false then.
func (g *JobGroups) ThawForSleep(dir string) bool {
	if g == nil || g.Tree == nil {
		return false
	}
	ok, err := g.releaseFor(holdSleep, dir)
	if err != nil {
		g.Tree.Logf("sleep-hold: thaw %s failed: %v", dir, err)
	}
	if ok {
		g.Tree.Logf("sleep-hold: thawed %s/ thread=%s", filepath.Base(dir), g.threadOf(dir))
	}
	return ok
}

// EndSleep ends the sleep hold: what it kept runs again, except what the
// guard or the owner's freeze keeps. It returns the thaws.
func (g *JobGroups) EndSleep() int {
	if g == nil || g.Tree == nil {
		return 0
	}
	n, had := g.endHold(holdSleep)
	if had > 0 {
		g.Tree.Logf("sleep-hold: ended, thawed %d cgroups", n)
	}
	return n
}

// threadOf is the thread whose cgroup holds dir, "" when none does.
func (g *JobGroups) threadOf(dir string) string {
	for _, c := range g.Tree.ThreadCgroups() {
		if strings.HasPrefix(dir, c.Dir+string(filepath.Separator)) {
			return c.Name
		}
	}
	return ""
}

// populated says the cgroup at dir has a process in it or below it.
func populated(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup.events"))
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "populated 1" {
			return true
		}
	}
	return false
}
