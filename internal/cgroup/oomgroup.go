package cgroup

// V0.oom-group-job (#967, decision #970 option A): a thread's heavy work, not
// its agent, is the unit the kernel's OOM killer ends.
//
// A thread's scope starts with OOMPolicy=continue (memory.oom.group=0), and
// fyrd writes memory.oom.group=1 on job/ and undeclared/ as it makes them.
// The kernel takes the highest ancestor of the victim with the group set
// (mem_cgroup_get_oom_group), so a global or a scope's OOM whose victim is a
// job ends job/ (or undeclared/) whole and leaves cli/ (the agent, its MCP
// servers) running. cli/ keeps memory.oom.group=0: work the guard has not
// moved yet runs there, and the kernel then kills its largest process, the
// heavy one, alone.
//
// Each tick fyrd reads, per thread cgroup:
//   - job/ and undeclared/: memory.events oom_group_kill (the kernel ended
//     the group) and user.oomd_ooms (systemd-oomd ended it): the agent is told
//     its command was killed for memory;
//   - cli/: memory.events oom_kill (the kernel killed a process there) and
//     user.oomd_ooms. oomd now sees cli/, job/ and undeclared/ as separate
//     candidates. When it ends cli/, fyrd ends job/ and undeclared/ of that
//     scope at once, so no job runs on without its agent: the outcome is a
//     whole thread, as before.

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// oomGroupFile is the cgroup file that makes a cgroup one unit for the
// kernel's OOM killer and one candidate for systemd-oomd.
const oomGroupFile = "memory.oom.group"

// groupOOM sets memory.oom.group=1 on a job cgroup fyrd just made. A cgroup
// without the memory controller has no such file and is left alone (a test's
// plain directory, or a thread cgroup that enabled no controller yet).
func groupOOM(dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, oomGroupFile), os.O_WRONLY, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	_, err = f.WriteString("1")
	return err
}

// OOMKill is one kill for memory fyrd saw in a thread's cgroup.
type OOMKill struct {
	Thread string // the thread's cgroup name (its id)
	// Group: "job", "undeclared" or "cli" (cli/: a process the kernel chose,
	// or the agent itself when By is "oomd").
	Group string
	By    string // "kernel" or "oomd"
	// Class and Peak: the job's class and what it learned (bytes; 0 when
	// unknown). Reached: the cgroup's memory.peak (0 when unknown).
	Class   string
	Peak    uint64
	Reached uint64
	// Ended: the processes fyrd killed after oomd ended cli/ (job/ and
	// undeclared/ of that scope).
	Ended int
}

// oomCounts are a cgroup's kill counters at the last read.
type oomCounts struct{ kernel, oomd uint64 }

func (g *JobGroups) readOOMCounts(dir, key string) (oomCounts, bool) {
	k, ok := readKey(filepath.Join(dir, "memory.events"), key)
	ooms := oomdOoms
	if g.oomdOoms != nil {
		ooms = g.oomdOoms
	}
	o := ooms(dir)
	return oomCounts{k, o}, ok || o > 0
}

// oomdOoms is systemd-oomd's count of its kills of dir: it raises the xattr
// user.oomd_ooms before each one (oomd-util.c, oomd_cgroup_kill, v262).
func oomdOoms(dir string) uint64 {
	buf := make([]byte, 32)
	n, err := getxattr(dir, "user.oomd_ooms", buf)
	if err != nil || n <= 0 {
		return 0
	}
	v, _ := strconv.ParseUint(strings.TrimSpace(string(buf[:n])), 10, 64)
	return v
}

// CheckOOM reads every thread cgroup's kill counters and reports each kill
// since the last call to OOMKilled. A cgroup seen for the first time sets its
// baseline, unless fyrd made it since the last call (its counters start at 0):
// what an earlier fyrd saw is not told twice. The sampler's Tick calls it.
func (g *JobGroups) CheckOOM() {
	if g == nil || g.Tree == nil {
		return
	}
	g.mu.Lock()
	first := !g.oomStarted
	g.oomStarted = true
	if g.oomSeen == nil {
		g.oomSeen = map[string]oomCounts{}
	}
	g.mu.Unlock()
	live := map[string]bool{}
	for _, c := range g.Tree.threadCgroups() {
		if c.Name == DeployDir || c.Name == "probe" {
			continue
		}
		for _, grp := range []string{jobDir, undeclaredDir, CLIDir} {
			d := filepath.Join(c.Dir, grp)
			key := "oom_group_kill"
			if grp == CLIDir {
				key = "oom_kill"
			}
			now, ok := g.readOOMCounts(d, key)
			if !ok && !pathExists(d) {
				continue
			}
			live[d] = true
			g.mu.Lock()
			was, seen := g.oomSeen[d]
			g.oomSeen[d] = now
			g.mu.Unlock()
			if !seen && first {
				continue // what the last fyrd may have told
			}
			g.reportOOM(c, grp, d, was, now)
		}
	}
	g.mu.Lock()
	for d := range g.oomSeen {
		if !live[d] {
			delete(g.oomSeen, d)
		}
	}
	g.mu.Unlock()
}

// made sets memory.oom.group=1 on a job cgroup (job/ or undeclared/) that
// Mkdir just made or found, and gives it a zero baseline when new to
// CheckOOM, so a kill before the next CheckOOM is still told.
func (g *JobGroups) made(dir string) {
	if err := groupOOM(dir); err != nil {
		g.Tree.logf("cgroups: %s: %s: %v", dir, oomGroupFile, err)
	}
	g.mu.Lock()
	if g.oomSeen == nil {
		g.oomSeen = map[string]oomCounts{}
	}
	if _, ok := g.oomSeen[dir]; !ok {
		g.oomSeen[dir] = oomCounts{}
	}
	g.mu.Unlock()
}

func (g *JobGroups) reportOOM(c threadCg, grp, d string, was, now oomCounts) {
	by := ""
	switch {
	case now.oomd > was.oomd:
		by = "oomd"
	case now.kernel > was.kernel:
		by = "kernel"
	default:
		return
	}
	k := OOMKill{Thread: c.Name, Group: grp, By: by, Reached: readBytes(filepath.Join(d, "memory.peak"))}
	if grp != CLIDir && g.Size != nil {
		s := g.Size(c.Name, grp == undeclaredDir)
		k.Class, k.Peak = s.Class, s.Peak
	}
	if grp == CLIDir && by == "oomd" {
		// oomd ended the agent: end the rest of its scope, so no job runs
		// on without the agent that waits for it.
		for _, w := range []string{jobDir, undeclaredDir} {
			wd := filepath.Join(c.Dir, w)
			ps := treePIDs(wd)
			if len(ps) == 0 {
				continue
			}
			release := releaseMemory(ps)
			if err := put(wd, "cgroup.kill", "1"); err != nil {
				release(false)
				g.Tree.logf("cgroups: oomd ended the agent of %s; could not end its %s: %v", c.Name, w, err)
				continue
			}
			release(true)
			k.Ended += len(ps)
		}
		g.Tree.logf("cgroups: oomd ended the agent of thread=%s (cli/); ended its work too: procs=%d", c.Name, k.Ended)
	} else {
		g.Tree.logf("cgroups: %s killed %s/ of thread=%s for memory: class=%q learned=%d reached=%d", by, grp, c.Name, k.Class, k.Peak, k.Reached)
	}
	if g.OOMKilled != nil {
		g.OOMKilled(k)
	}
}
