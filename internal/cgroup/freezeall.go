package cgroup

// V0.freeze-all: the owner freezes all work on this host. Every thread's
// cgroup leaves (cli/, job/, undeclared/) are frozen, the agent CLI with its
// work, and thawed again on the owner's press. The guard keeps its own
// freezes meanwhile: a guard thaw of a leaf the owner froze is remembered and
// not written, and a leaf the guard held frozen before stays frozen after.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// FreezeAll freezes every thread's work on this host, its CLI included. It
// is idempotent; a later call freezes leaves made since. It returns the
// number of leaves frozen by this call.
func (g *JobGroups) FreezeAll() int {
	if g == nil || g.Tree == nil {
		return 0
	}
	g.mu.Lock()
	if !g.all {
		g.all = true
		g.allDirs = map[string]bool{}
		g.guardWants = map[string]bool{}
	}
	g.mu.Unlock()
	n := 0
	for _, c := range g.Tree.threadCgroups() {
		if c.Name == DeployDir || c.Name == "probe" {
			continue
		}
		// A scope's CLI starts in the scope itself, whose cgroup.freeze is
		// root's: move it into cli/ first, which fyrd may freeze.
		g.Tree.splitDir(c.Name, c.Dir)
		es, _ := os.ReadDir(c.Dir)
		for _, e := range es {
			if !e.IsDir() {
				continue
			}
			d := filepath.Join(c.Dir, e.Name())
			g.mu.Lock()
			done := g.allDirs[d]
			g.mu.Unlock()
			if done {
				continue
			}
			held := readFreeze(d)
			if err := put(d, "cgroup.freeze", "1"); err != nil {
				g.Tree.logf("freeze-all: %s/ thread=%s failed: %v", e.Name(), c.Name, err)
				continue
			}
			g.mu.Lock()
			g.allDirs[d] = true
			if held {
				g.guardWants[d] = true // the guard's own freeze outlives the owner's
			}
			g.mu.Unlock()
			n++
		}
	}
	if n > 0 {
		g.Tree.logf("freeze-all: froze %d cgroups", n)
	}
	return n
}

// ThawAll ends the owner's freeze: every leaf FreezeAll froze runs again,
// except the ones the guard still holds frozen.
func (g *JobGroups) ThawAll() int {
	if g == nil || g.Tree == nil {
		return 0
	}
	g.mu.Lock()
	dirs, wants := g.allDirs, g.guardWants
	g.all, g.allDirs, g.guardWants = false, nil, nil
	g.mu.Unlock()
	n := 0
	for d := range dirs {
		if wants[d] {
			continue
		}
		if err := put(d, "cgroup.freeze", "0"); err == nil {
			n++
		} else if !os.IsNotExist(err) {
			g.Tree.logf("freeze-all: thaw %s failed: %v", d, err)
		}
	}
	if len(dirs) > 0 {
		g.Tree.logf("freeze-all: thawed %d cgroups", n)
	}
	return n
}

// AllFrozen reports the owner's freeze.
func (g *JobGroups) AllFrozen() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.all
}

// setFreeze is the guard's write of a leaf's cgroup.freeze. While the owner's
// freeze holds a leaf, a thaw is only remembered, so the guard cannot let
// the owner's frozen work run; ThawAll then leaves frozen what the guard
// froze last.
func (g *JobGroups) setFreeze(dir, v string) error {
	g.mu.Lock()
	if g.all && g.allDirs[dir] {
		if v == "1" {
			g.guardWants[dir] = true
		} else {
			delete(g.guardWants, dir)
		}
		g.mu.Unlock()
		return nil // frozen already, and stays so until ThawAll
	}
	g.mu.Unlock()
	return put(dir, "cgroup.freeze", v)
}

// moving says whether the guard may move processes between a thread's
// leaves now: not while the owner's freeze holds, since a process moved
// into a leaf that is not frozen would run again.
func (g *JobGroups) moving() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.all
}

func readFreeze(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup.freeze"))
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

// stopAll is the key prefix of the owner's freeze on a host without cgroups.
const stopAll = "all/"

// FreezeAll stops every thread's process tree, its CLI first, on a host
// without the cgroup tree (V0.freeze-all). Idempotent; a later call stops
// what started since. It returns the number of threads stopped by this call.
func (p *ProcStops) FreezeAll() int {
	if !p.ready() {
		return 0
	}
	p.mu.Lock()
	p.all = true
	p.mu.Unlock()
	n := 0
	for thread := range p.CLIs() {
		if p.stopUnder(stopAll+thread, thread, true, func(t procTable, kids map[int][]int, cli int) []int {
			return under(kids, cli)
		}) {
			n++
		}
	}
	if n > 0 {
		log.Printf("freeze-all: stopped %d threads", n)
	}
	return n
}

// ThawAll resumes what FreezeAll stopped, except what a guard stop still
// holds.
func (p *ProcStops) ThawAll() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	p.all = false
	p.mu.Unlock()
	if !p.ready() {
		return 0
	}
	p.stopMu.Lock()
	p.loadStopped()
	var keys []string
	for k := range p.stopped {
		if strings.HasPrefix(k, stopAll) {
			keys = append(keys, k)
		}
	}
	p.stopMu.Unlock()
	for _, k := range keys {
		p.cont(k)
	}
	if len(keys) > 0 {
		log.Printf("freeze-all: resumed %d threads", len(keys))
	}
	return len(keys)
}

// AllFrozen reports the owner's freeze.
func (p *ProcStops) AllFrozen() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.all
}

// heldElsewhere is the pids a key other than key keeps stopped, where one
// side is the owner's freeze: a guard thaw leaves the owner's stop, and the
// owner's thaw leaves a guard's. Holds stopMu.
func (p *ProcStops) heldElsewhere(key string) map[int]bool {
	mineAll := strings.HasPrefix(key, stopAll)
	out := map[int]bool{}
	for k, ps := range p.stopped {
		if k == key || strings.HasPrefix(k, stopAll) == mineAll {
			continue
		}
		for _, pid := range ps {
			out[pid] = true
		}
	}
	return out
}
