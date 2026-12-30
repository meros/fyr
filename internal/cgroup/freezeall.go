package cgroup

// the owner freezes all work on this host. Every thread's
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

// The holds that freeze leaves beside the guard: the owner's freeze of all
// work, and the sleep hold (sleepfreeze.go, V0.sleep-hold). A leaf any hold
// keeps is frozen; it thaws when the last hold lets it go, unless the guard
// wants it frozen then.
const (
	holdAll   = "all"
	holdSleep = "sleep"
)

// begin starts hold h. Holds mu.
func (g *JobGroups) beginLocked(h string) {
	if g.holds == nil {
		g.holds = map[string]map[string]bool{}
	}
	if g.holds[h] == nil {
		g.holds[h] = map[string]bool{}
	}
	if g.guardWants == nil {
		g.guardWants = map[string]bool{}
	}
}

// heldLocked says some hold keeps d frozen. Holds mu.
func (g *JobGroups) heldLocked(d string) bool {
	for _, ds := range g.holds {
		if ds[d] {
			return true
		}
	}
	return false
}

// freezeFor freezes d for hold h: false when h keeps it already. A leaf the
// guard held frozen before stays the guard's after every hold lets go.
func (g *JobGroups) freezeFor(h, d string) (bool, error) {
	g.mu.Lock()
	g.beginLocked(h)
	if g.holds[h][d] {
		g.mu.Unlock()
		return false, nil
	}
	other := g.heldLocked(d)
	g.mu.Unlock()
	held := false
	if !other {
		held = readFreeze(d)
		if err := put(d, "cgroup.freeze", "1"); err != nil {
			return false, err
		}
	}
	g.mu.Lock()
	if g.holds[h] == nil { // the hold ended meanwhile
		g.mu.Unlock()
		if !other {
			put(d, "cgroup.freeze", "0")
		}
		return false, nil
	}
	g.holds[h][d] = true
	if held {
		g.guardWants[d] = true // the guard's own freeze outlives the hold
	}
	g.mu.Unlock()
	return true, nil
}

// releaseFor lets hold h's freeze of d go: the leaf thaws when no other
// hold keeps it and the guard does not want it frozen. It reports a thaw.
func (g *JobGroups) releaseFor(h, d string) (bool, error) {
	g.mu.Lock()
	if !g.holds[h][d] {
		g.mu.Unlock()
		return false, nil
	}
	delete(g.holds[h], d)
	keep := g.heldLocked(d) || g.guardWants[d]
	if !g.heldLocked(d) {
		delete(g.guardWants, d)
	}
	g.mu.Unlock()
	if keep {
		return false, nil
	}
	if err := put(d, "cgroup.freeze", "0"); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// endHold lets every leaf of hold h go and ends it; it returns the thaws.
func (g *JobGroups) endHold(h string) (thawed int, had int) {
	g.mu.Lock()
	var dirs []string
	for d := range g.holds[h] {
		dirs = append(dirs, d)
	}
	g.mu.Unlock()
	for _, d := range dirs {
		ok, err := g.releaseFor(h, d)
		if err != nil {
			g.Tree.Logf("%s: thaw %s failed: %v", holdName(h), d, err)
		}
		if ok {
			thawed++
		}
	}
	g.mu.Lock()
	delete(g.holds, h)
	g.mu.Unlock()
	return thawed, len(dirs)
}

func holdName(h string) string {
	if h == holdAll {
		return "freeze-all"
	}
	return h + "-hold"
}

// FreezeAll freezes every thread's work on this host, its CLI included. It
// is idempotent; a later call freezes leaves made since. It returns the
// number of leaves frozen by this call.
func (g *JobGroups) FreezeAll() int {
	if g == nil || g.Tree == nil {
		return 0
	}
	g.mu.Lock()
	g.beginLocked(holdAll)
	g.mu.Unlock()
	n := 0
	for _, c := range g.Tree.ThreadCgroups() {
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
			ok, err := g.freezeFor(holdAll, filepath.Join(c.Dir, e.Name()))
			if err != nil {
				g.Tree.Logf("freeze-all: %s/ thread=%s failed: %v", e.Name(), c.Name, err)
				continue
			}
			if ok {
				n++
			}
		}
	}
	if n > 0 {
		g.Tree.Logf("freeze-all: froze %d cgroups", n)
	}
	return n
}

// ThawAll ends the owner's freeze: every leaf FreezeAll froze runs again,
// except the ones the guard or another hold still keeps frozen.
func (g *JobGroups) ThawAll() int {
	if g == nil || g.Tree == nil {
		return 0
	}
	n, had := g.endHold(holdAll)
	if had > 0 {
		g.Tree.Logf("freeze-all: thawed %d cgroups", n)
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
	return g.holds[holdAll] != nil
}

// setFreeze is the guard's write of a leaf's cgroup.freeze. While a hold
// keeps a leaf, a thaw is only remembered, so the guard cannot let held work
// run; the last hold's thaw then leaves frozen what the guard froze last.
func (g *JobGroups) setFreeze(dir, v string) error {
	g.mu.Lock()
	if g.heldLocked(dir) {
		if v == "1" {
			g.guardWants[dir] = true
		} else {
			delete(g.guardWants, dir)
		}
		g.mu.Unlock()
		return nil // frozen already, and stays so until the holds let go
	}
	g.mu.Unlock()
	return put(dir, "cgroup.freeze", v)
}

// moving says whether the guard may move processes between a thread's
// leaves now: not while a hold keeps leaves frozen, since a process moved
// into a leaf that is not frozen would run again.
func (g *JobGroups) moving() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.holds) == 0
}

func readFreeze(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup.freeze"))
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

// stopAll is the key prefix of the owner's freeze on a host without cgroups.
const stopAll = "all/"

// FreezeAll stops every thread's process tree, its CLI first, on a host
// without the cgroup tree. Idempotent; a later call stops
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
		if p.stopUnder(stopAll+thread, thread, true, func(t ProcTable, kids map[int][]int, cli int) []int {
			return Under(kids, cli)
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
