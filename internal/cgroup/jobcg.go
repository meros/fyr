package cgroup

// Decision 0029 slice S5 (#189): a slot holder's heavy job in a cgroup of its
// own, agents/<thread>/job/, so the memory guard can freeze it without
// freezing the agent's CLI. The command is never rewritten (a rewrite at the
// gate would need an "allow" decision, which would skip auto mode's own
// check of the whole command): fyrd finds the job's processes in the thread's
// cli/ leaf by their command line and moves them. the thread's
// cgroup enables cpu and memory for its children, so job/ and undeclared/
// carry the job's own memory.high, and a cpu.max of "max" (joblimit.go).

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/procfs"
)

// JobDir is the name of a thread's job cgroup.
const JobDir = "job"

// JobGroups keeps the slot holders' jobs in their own cgroups. With a nil Tree
// nothing is moved; a host without the tree pauses a job with SIGSTOP through
// ProcStops instead (procstop.go).
type JobGroups struct {
	Tree *Tree
	Proc string // default /proc

	mu      sync.Mutex
	frozen  map[string]bool
	needles map[string]string // thread → its newest heavy command's text
	held    map[string]bool   // the holders at the last Tick
	// the undeclared work frozen per thread, and the Bash commands
	// the gate saw per thread (oldest first, at most maxBashes).
	ufrozen map[string]bool
	bashes  map[string][]string
	// when each thread's frozen work was last moved to swap
	// (zero while a reclaim runs).
	reclaimed map[string]time.Time
	// when a reclaim near oomd's limit was last skipped and
	// logged, and the undeclared cgroups whose limit is lifted while their
	// parts take turns.
	reclaimSkipped time.Time
	turns          map[string]bool
	// Live says thread's episode of undeclared work goes on (the detector
	// still flags it); nil is always. umu orders a rotation
	// (the engine's tick) and an episode's end (EndUndeclared, on the
	// sampler's goroutine), so a rotation after the end does not make and
	// freeze u*/ again. Taken before mu.
	Live func(thread string) bool
	umu  sync.Mutex

	// Size says the class of thread's job (declared, or its
	// undeclared work) and what the class learned; Raise raises a class's
	// learned peak after its job hit its limit. Both optional: without Size
	// a job gets no limit. sized: the limits written, per job cgroup.
	Size  func(thread string, undeclared bool) resource.JobSize
	Raise func(class string)
	// Limit is the guard's policy for a job's limits (guard.JobLimit): it decides them from what sizeJob reads, and the job
	// groups write them. Without it a job gets no limit.
	Limit func(resource.LimitAsk) resource.LimitAnswer
	Cores int // the host's CPUs for the agents' capacity; default runtime.NumCPU()
	// N is the host's `slots` setting: a class under resource.LearnRuns runs is
	// sized no smaller than the prior, 1/N of the agents.
	// 0 sizes it as learned.
	N int
	// Limited hears each `guard: job limit` written:
	// the memory.high ("max" or bytes), why, the agents' budget and the
	// class's runs. Optional.
	Limited func(thread, class, why, high string, budget uint64, runs int)
	sized   map[string]sizedJob

	// the holds that freeze leaves beside the guard (freezeall.go):
	// the owner's freeze of all work and the sleep hold, each with the
	// leaves it keeps, and the leaves the guard wants frozen after them.
	holds      map[string]map[string]bool
	guardWants map[string]bool

	// OOMKilled hears each kill for memory in a thread's
	// job/, undeclared/ or cli/ (oomgroup.go). Optional. oomSeen: each
	// cgroup's kill counters at the last CheckOOM.
	OOMKilled  func(OOMKill)
	oomSeen    map[string]oomCounts
	oomStarted bool
	oomdOoms   func(dir string) uint64 // tests; nil reads user.oomd_ooms
}

// undeclaredDir is the name of a thread's undeclared-work cgroup, beside job/
// so a declared and an undeclared job never mix.
const undeclaredDir = "undeclared"

const maxBashes = 10

func (g *JobGroups) proc() string {
	if g.Proc == "" {
		return "/proc"
	}
	return g.Proc
}

func (g *JobGroups) dir(thread string) string {
	return filepath.Join(g.threadDir(thread), JobDir)
}

func (g *JobGroups) threadDir(thread string) string {
	return g.Tree.ThreadDir(UnsafeChars.ReplaceAllString(thread, "_"))
}

// jobDirs are thread's job cgroups that exist, in every scope of the thread
// (V0.restart-frozen-job): a restart starts the new CLI in the next scope
// while the job the guard froze runs on, frozen, in the old one. A job is
// still one job to the guard: it freezes, thaws, ends and kills all of them,
// and the job is gone only when every one is empty. Without any it is the
// newest scope's job/, which Sync makes; Sync moves new work only there.
func (g *JobGroups) jobDirs(thread string) []string { return g.existing(thread, JobDir) }

// udirs are thread's undeclared-work cgroups that exist, as jobDirs.
func (g *JobGroups) udirs(thread string) []string { return g.existing(thread, undeclaredDir) }

func (g *JobGroups) existing(thread, leaf string) []string {
	var out []string
	for _, td := range g.Tree.threadDirs(UnsafeChars.ReplaceAllString(thread, "_")) {
		if d := filepath.Join(td, leaf); pathExists(d) {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		out = []string{filepath.Join(g.threadDir(thread), leaf)}
	}
	return out
}

// empty reports that cgroup d holds no process any more, or is gone; false
// while a process is in it, and for a cgroup that does not say (no
// cgroup.events).
func empty(d string) bool {
	raw, err := os.ReadFile(filepath.Join(d, "cgroup.events"))
	if err != nil {
		return os.IsNotExist(err) && !pathExists(d)
	}
	return strings.Contains(string(raw), "populated 0")
}

// ppid is a process's parent; 0 when gone.
func (g *JobGroups) ppid(pid int) int {
	st, _ := procfs.ReadStat(g.proc(), pid)
	return st.PPID
}

func (g *JobGroups) cmdline(pid int) string { return procfs.Cmdline(g.proc(), pid) }

func Pids(file string) []int {
	b, _ := os.ReadFile(file)
	var out []int
	for _, f := range strings.Fields(string(b)) {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// Sync moves thread's job into its job cgroup: the topmost processes of the
// thread's cgroup whose command line holds needle (the heavy command), and
// every process descended from them; the processes they start later are
// born there. Processes already moved are not read again. Call it on every
// tick while the thread holds a slot.
func (g *JobGroups) Sync(thread, needle string) {
	if g == nil || g.Tree == nil || strings.TrimSpace(needle) == "" || !g.moving() {
		return
	}
	td := g.threadDir(thread)
	g.Tree.splitDir(UnsafeChars.ReplaceAllString(thread, "_"), td) // a scope's CLI moves to cli/ first
	in := threadPids(td)
	if len(in) == 0 {
		return
	}
	here := map[int]bool{}
	for _, p := range in {
		here[p] = true
	}
	parent := map[int]int{}
	for _, p := range in {
		parent[p] = g.ppid(p)
	}
	jd := g.dir(thread)
	inJob := map[int]bool{}
	for _, p := range Pids(filepath.Join(jd, "cgroup.procs")) {
		inJob[p] = true
	}
	// A process belongs to the job when it or an ancestor (in this cgroup,
	// or already in the job) runs the command.
	matches := map[int]bool{}
	var belongs func(p, depth int) bool
	belongs = func(p, depth int) bool {
		if depth > 64 || p <= 1 {
			return false
		}
		if inJob[p] {
			return true
		}
		if m, ok := matches[p]; ok {
			return m
		}
		m := strings.Contains(g.cmdline(p), needle)
		if !m {
			if pp, ok := parent[p]; ok && (here[pp] || inJob[pp]) {
				m = belongs(pp, depth+1)
			}
		}
		matches[p] = m
		return m
	}
	var move []int
	for _, p := range in {
		if belongs(p, 0) {
			move = append(move, p)
		}
	}
	if len(move) == 0 {
		return
	}
	if err := os.Mkdir(jd, 0o755); err != nil && !os.IsExist(err) {
		g.Tree.Logf("cgroups: job of %s: %v", thread, err)
		return
	}
	g.made(jd)
	g.sizeJob(thread, jd, false) // before the job grows in it
	for _, p := range move {
		// A process that ended meanwhile cannot move; the next tick tries the rest.
		os.WriteFile(filepath.Join(jd, "cgroup.procs"), []byte(strconv.Itoa(p)), 0o644)
	}
}

// Has reports a job cgroup for thread, in any of its scopes.
func (g *JobGroups) Has(thread string) bool {
	if g == nil || g.Tree == nil {
		return false
	}
	return pathExists(g.jobDirs(thread)[0])
}

// Freeze freezes thread's job (not its CLI), in every scope of the thread;
// false without a job cgroup, or when none would freeze.
func (g *JobGroups) Freeze(thread string) bool {
	if !g.Has(thread) {
		return false
	}
	froze := false
	for _, d := range g.jobDirs(thread) {
		froze = g.setFreeze(d, "1") == nil || froze
	}
	if !froze {
		return false
	}
	g.mu.Lock()
	if g.frozen == nil {
		g.frozen = map[string]bool{}
	}
	g.frozen[thread] = true
	g.mu.Unlock()
	g.ReclaimFrozen(thread)
	return true
}

// Thaw lets thread's job run again.
func (g *JobGroups) Thaw(thread string) {
	if g == nil || g.Tree == nil {
		return
	}
	if g.Has(thread) {
		for _, d := range g.jobDirs(thread) {
			g.setFreeze(d, "0")
		}
	}
	g.mu.Lock()
	delete(g.frozen, thread)
	g.mu.Unlock()
}

// FrozenUsec is the time thread's job cgroup (or its undeclared-work cgroup)
// has spent frozen, from cgroup.stat.local frozen_usec where the kernel has it; false
// without it. the thread is told how long it was frozen.
func (g *JobGroups) FrozenUsec(thread string, undeclared bool) (uint64, bool) {
	if g == nil || g.Tree == nil {
		return 0, false
	}
	ds := g.jobDirs(thread)
	if undeclared {
		ds = g.udirs(thread)
	}
	// Each cgroup's own clock: the one frozen longest is the work's.
	var most uint64
	found := false
	for _, d := range ds {
		if u, ok := ReadKey(filepath.Join(d, "cgroup.stat.local"), "frozen_usec"); ok {
			most, found = max(most, u), true
		}
	}
	return most, found
}

// Frozen reports thread's job frozen by Freeze, or its undeclared work by
// FreezeUndeclared.
func (g *JobGroups) Frozen(thread string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.frozen[thread] || g.ufrozen[thread]
}

// Bash keeps a Bash command the gate hook saw from thread (any command: the
// undeclared work's command is found among them).
func (g *JobGroups) Bash(thread, command string) {
	if g == nil || strings.TrimSpace(command) == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.bashes == nil {
		g.bashes = map[string][]string{}
	}
	b := append(g.bashes[thread], command)
	if len(b) > maxBashes {
		b = b[len(b)-maxBashes:]
	}
	g.bashes[thread] = b
}

// Bashes are thread's newest Bash commands, oldest first.
func (g *JobGroups) Bashes(thread string) []string {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.bashes[thread]...)
}

func (g *JobGroups) udir(thread string) string {
	return filepath.Join(g.threadDir(thread), undeclaredDir)
}

// HasUndeclared reports an undeclared-work cgroup for thread, in any of its
// scopes.
func (g *JobGroups) HasUndeclared(thread string) bool {
	if g == nil || g.Tree == nil {
		return false
	}
	return pathExists(g.udirs(thread)[0])
}

// UndeclaredEmpty reports that thread's undeclared-work cgroup holds no
// process any more, or is gone: what was frozen in it ended, so the freeze
// holds nothing (decision 0032 slice 1). False while a process is in it.
func (g *JobGroups) UndeclaredEmpty(thread string) bool {
	if g == nil || g.Tree == nil {
		return false
	}
	for _, d := range g.udirs(thread) {
		if !empty(d) {
			return false
		}
	}
	return true
}

// JobEmpty reports that thread's job cgroup holds no process any more, or is
// gone: the job ended while frozen, so its freeze holds nothing (as UndeclaredEmpty for undeclared work). False while a process is in it, and
// for a cgroup that does not say (no cgroup.events).
func (g *JobGroups) JobEmpty(thread string) bool {
	if g == nil || g.Tree == nil {
		return false
	}
	for _, d := range g.jobDirs(thread) {
		if !empty(d) {
			return false
		}
	}
	return true
}

// FreezeUndeclared moves the roots and all their descendants into
// agents/<thread>/undeclared/ and freezes it; the CLI, its
// MCP servers and any resident stay. A process that ends during the move is
// skipped. False without a tree, without roots, or when nothing could be moved.
//
// like a rotation, a freeze of a thread whose episode ended
// (Live false) does nothing, under umu, which EndUndeclared also takes: the
// caller read the flags before the end may have thawed and removed the work.
func (g *JobGroups) FreezeUndeclared(thread string, roots []Root) bool {
	if g == nil {
		return false
	}
	g.umu.Lock()
	defer g.umu.Unlock()
	if g.Live != nil && !g.Live(thread) || !g.moving() {
		return false
	}
	if g.Tree == nil || len(roots) == 0 {
		return false
	}
	td := g.threadDir(thread)
	g.Tree.splitDir(UnsafeChars.ReplaceAllString(thread, "_"), td)
	in := threadPids(td)
	children := map[int][]int{}
	here := map[int]bool{}
	for _, p := range in {
		here[p] = true
		if pp := g.ppid(p); pp > 0 {
			children[pp] = append(children[pp], p)
		}
	}
	seen := map[int]bool{}
	var move []int
	var walk func(p int)
	walk = func(p int) {
		if seen[p] {
			return
		}
		seen[p] = true
		move = append(move, p)
		kids := children[p]
		sort.Ints(kids)
		for _, c := range kids {
			walk(c)
		}
	}
	rs := make([]int, 0, len(roots))
	for _, r := range roots {
		rs = append(rs, r.PID)
	}
	sort.Ints(rs)
	for _, r := range rs {
		if here[r] {
			seen[r] = true
			move = append(move, r)
		}
	}
	for _, r := range rs {
		for _, c := range children[r] {
			walk(c)
		}
	}
	ud := g.udir(thread)
	// A thaw leaves the work in ud: a later freeze of the episode has nothing
	// to move and still has work to hold.
	if len(move) == 0 && !holdsWork(ud) {
		return false
	}
	if err := os.Mkdir(ud, 0o755); err != nil && !os.IsExist(err) {
		g.Tree.Logf("cgroups: undeclared work of %s: %v", thread, err)
		return false
	}
	g.made(ud)
	g.sizeJob(thread, ud, true)
	for _, p := range move {
		// A process that ended meanwhile cannot move; the rest does.
		os.WriteFile(filepath.Join(ud, "cgroup.procs"), []byte(strconv.Itoa(p)), 0o644)
	}
	if err := g.setFreeze(ud, "1"); err != nil {
		return false
	}
	g.mu.Lock()
	if g.ufrozen == nil {
		g.ufrozen = map[string]bool{}
	}
	g.ufrozen[thread] = true
	g.mu.Unlock()
	g.ReclaimFrozen(thread)
	return true
}

// ThawUndeclared lets thread's undeclared work run again.
func (g *JobGroups) ThawUndeclared(thread string) {
	if g == nil || g.Tree == nil {
		return
	}
	uds := g.udirs(thread)
	if g.HasUndeclared(thread) {
		for _, ud := range uds {
			g.setFreeze(ud, "0")
			for _, d := range unitDirs(ud) { // decision 0032 slice 2
				g.setFreeze(d, "0")
			}
		}
	}
	g.mu.Lock()
	delete(g.ufrozen, thread)
	g.mu.Unlock()
	for _, ud := range uds {
		g.endTurns(thread, ud) // its limit comes back
	}
}

// EndUndeclared thaws thread's undeclared work and removes its cgroup once
// empty (the kernel refuses while a process is left; a later call tries again).
// under umu, so a rotation the engine runs meanwhile either
// came before it or sees the episode ended.
func (g *JobGroups) EndUndeclared(thread string) {
	if g != nil {
		g.umu.Lock()
		defer g.umu.Unlock()
	}
	g.ThawUndeclared(thread)
	if g == nil || g.Tree == nil {
		return
	}
	g.CheckOOM() // a kill that ended the work is told before its cgroup goes
	for _, ud := range g.udirs(thread) {
		for _, d := range unitDirs(ud) {
			removeEmptyGroup(d)
		}
		removeEmptyGroup(ud)
		g.forgetSize(ud)
	}
}

// removeEmptyGroup removes a cgroup that holds no process. A plain directory
// (tests) holds the files fyrd wrote; the kernel's rmdir needs none of this.
func removeEmptyGroup(dir string) {
	if len(Pids(filepath.Join(dir, "cgroup.procs"))) > 0 {
		return
	}
	for _, f := range []string{"cgroup.procs", "cgroup.freeze", "memory.high", "cpu.max", oomGroupFile} {
		os.Remove(filepath.Join(dir, f))
	}
	os.Remove(dir)
}

// End thaws thread's job and removes its cgroup once empty (the slot went
// back); the kernel refuses while a process is left, and a later End or the
// thread's Release tries again.
func (g *JobGroups) End(thread string) {
	g.Thaw(thread)
	if g == nil || g.Tree == nil {
		return
	}
	for _, jd := range g.jobDirs(thread) {
		if len(Pids(filepath.Join(jd, "cgroup.procs"))) > 0 {
			continue
		}
		g.forgetSize(jd)
		removeEmptyGroup(jd)
	}
}

// Seen keeps the text of thread's newest heavy command, the needle Sync
// looks for.
func (g *JobGroups) Seen(thread, text string) {
	if g == nil || text == "" {
		return
	}
	g.mu.Lock()
	if g.needles == nil {
		g.needles = map[string]string{}
	}
	g.needles[thread] = text
	g.mu.Unlock()
}

// Tick syncs the holders' jobs (by their newest heavy command) and ends the
// jobs of the threads that no longer hold a slot. The sampler's Tick calls
// it, outside every lock.
func (g *JobGroups) Tick(held []string) {
	if g == nil || g.Tree == nil {
		return
	}
	now := map[string]bool{}
	g.mu.Lock()
	needles := make(map[string]string, len(g.needles))
	for k, v := range g.needles {
		needles[k] = v
	}
	was := g.held
	g.held = map[string]bool{}
	for _, h := range held {
		g.held[h] = true
	}
	g.mu.Unlock()
	for _, h := range held {
		now[h] = true
		if n := needles[h]; n != "" {
			g.Sync(h, n)
		}
	}
	g.resize()   // the swap valve, and the limits jobs hit
	g.CheckOOM() // before End removes a cgroup the kernel just emptied
	for h := range was {
		if !now[h] {
			g.End(h)
			g.mu.Lock()
			delete(g.needles, h)
			g.mu.Unlock()
		}
	}
}

// ThawLeftFrozen thaws, at a start, the work the last fyrd left frozen: a restart while the guard held a job/, undeclared/ or
// undeclared/u*/ frozen leaves it so, and the new engine knows nothing of it,
// so no episode ends and no thaw comes. Call it before the guard starts.
// Every thread cgroup the tree knows, in both layouts; one line per thaw.
func (g *JobGroups) ThawLeftFrozen() {
	g.thawGuardFrozen("left frozen by the last fyrd")
}

// LiftLeftCPUCaps lifts, at a start, the cpu.max an older fyrd wrote on a
// thread's job/, undeclared/ or undeclared/u*/ (V0.lift-left-cpu-caps). Jobs
// get no CPU cap any more (V0.job-cpu-uncapped), but a new fyrd sizes a job
// only when a command moves into it, so a cap from before the restart stayed
// as long as its cgroup lived. One line per lift.
func (g *JobGroups) LiftLeftCPUCaps() {
	if g == nil || g.Tree == nil {
		return
	}
	for _, c := range g.Tree.ThreadCgroups() {
		if c.Name == DeployDir || c.Name == "probe" {
			continue
		}
		ud := filepath.Join(c.Dir, undeclaredDir)
		for _, d := range append([]string{filepath.Join(c.Dir, JobDir), ud}, unitDirs(ud)...) {
			b, err := os.ReadFile(filepath.Join(d, "cpu.max"))
			if err != nil {
				continue
			}
			was := strings.TrimSpace(string(b))
			if was == "" || strings.HasPrefix(was, "max") {
				continue
			}
			rel, _ := filepath.Rel(c.Dir, d)
			if err := put(d, "cpu.max", "max"); err != nil {
				g.Tree.Logf("guard: job limit lift %s/ thread=%s failed: %v", rel, c.Name, err)
				continue
			}
			g.Tree.Logf("guard: job limit lifted %s/ thread=%s cpu=max was=%s reason=%q", rel, c.Name, cpuOr(was), "left by the last fyrd")
		}
	}
}

// ThawAtShutdown thaws any guard-frozen job/, undeclared/ or undeclared/u*/
// cgroup leaves during clean shutdown so a stopped fyrd leaves no user work
// stuck frozen. When the owner's FreezeAll holds, leaves stay frozen so
// FreezeAll holds seamlessly across restarts.
func (g *JobGroups) ThawAtShutdown() {
	g.EndSleep() // the sleep hold ends with this fyrd (V0.sleep-hold)
	if g.AllFrozen() {
		return
	}
	g.thawGuardFrozen("fyrd shutting down")
}

func (g *JobGroups) thawGuardFrozen(reason string) {
	if g == nil || g.Tree == nil {
		return
	}
	for _, c := range g.Tree.ThreadCgroups() {
		if c.Name == DeployDir || c.Name == "probe" {
			continue
		}
		ud := filepath.Join(c.Dir, undeclaredDir)
		for _, d := range append([]string{filepath.Join(c.Dir, JobDir), ud}, unitDirs(ud)...) {
			if b, err := os.ReadFile(filepath.Join(d, "cgroup.freeze")); err != nil || strings.TrimSpace(string(b)) != "1" {
				continue
			}
			rel, _ := filepath.Rel(c.Dir, d)
			if err := g.setFreeze(d, "0"); err != nil {
				g.Tree.Logf("guard: thaw %s/ thread=%s failed: %v", rel, c.Name, err)
				continue
			}
			g.Tree.Logf("guard: thawed %s/ thread=%s reason=%q", rel, c.Name, reason)
		}
	}
}
