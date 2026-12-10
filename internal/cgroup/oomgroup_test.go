// V0.oom-group-job (#967, decision #970 option A): a kernel OOM whose victim
// is a thread's heavy work ends that work's cgroup, never the agent's cli/;
// fyrd tells the agent, and when systemd-oomd ends a thread's cli/ fyrd ends
// the rest of that scope. The cgroupfs and /proc are plain directories.
package cgroup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// kernelOOMGroup is the cgroup the kernel's OOM killer ends for a victim in
// cgroup victim under OOM domain domain (mm/memcontrol.c,
// mem_cgroup_get_oom_group): the highest ancestor from the victim up to the
// domain with memory.oom.group=1; "" kills the victim's process alone.
func kernelOOMGroup(victim, domain string) string {
	got := ""
	for d := victim; ; d = filepath.Dir(d) {
		if b, _ := os.ReadFile(filepath.Join(d, oomGroupFile)); strings.TrimSpace(string(b)) == "1" {
			got = d
		}
		if d == domain || d == filepath.Dir(d) {
			return got
		}
	}
}

// The tree as systemd (OOMPolicy=continue) and fyrd (job/, undeclared/) make
// it: thread a with a job and undeclared work in two units, thread b idle.
func oomTree(t *testing.T) (Options, *Tree, string) {
	t.Helper()
	o, _, _ := scopeFS(t, false)
	tr := Setup(o)
	if tr == nil || tr.Layout() != LayoutScope {
		t.Fatal("no scope layout")
	}
	sd := filepath.Join(o.FS, slice, "fyr-agent-t_a.scope")
	write(t, filepath.Join(sd, oomGroupFile), "0")
	write(t, filepath.Join(sd, "cgroup.subtree_control"), "cpu memory")
	write(t, filepath.Join(sd, CLIDir, "cgroup.procs"), "1001\n")
	write(t, filepath.Join(sd, CLIDir, oomGroupFile), "0")
	for _, d := range []string{jobDir, undeclaredDir} {
		write(t, filepath.Join(sd, d, oomGroupFile), "0") // the kernel makes the file; fyrd sets it
	}
	write(t, filepath.Join(sd, undeclaredDir, "u1", "cgroup.procs"), "1004\n")
	write(t, filepath.Join(sd, undeclaredDir, "u1", oomGroupFile), "0")
	bd := filepath.Join(o.FS, slice, "fyr-agent-t_b.scope")
	write(t, filepath.Join(bd, oomGroupFile), "0")
	write(t, filepath.Join(bd, CLIDir, "cgroup.procs"), "2001\n")
	write(t, filepath.Join(bd, CLIDir, oomGroupFile), "0")
	return o, tr, sd
}

// (1) The scope starts with OOMPolicy=continue; fyrd sets memory.oom.group=1
// on job/ and undeclared/ as it makes them, and never on cli/.
func TestOOMGroupIsOnTheJobNotTheScope(t *testing.T) {
	t.Parallel()
	o, tr, sd := oomTree(t)
	_, wrap := tr.Launch("t_c")
	if !slices.Contains(wrap, "--property=OOMPolicy=continue") || slices.Contains(wrap, "--property=OOMPolicy=kill") {
		t.Fatalf("wrap %q", wrap)
	}
	proc := t.TempDir()
	fakeProc(t, proc, 1001, 1, "claude", "--output-format", "stream-json")
	fakeProc(t, proc, 1002, 1001, "/bin/zsh", "-c", "make lint")
	fakeProc(t, proc, 1003, 1002, "golangci-lint", "run")
	write(t, filepath.Join(sd, CLIDir, "cgroup.procs"), "1001\n1002\n1003\n")
	g := &JobGroups{Tree: tr, Proc: proc}
	g.Sync("t_a", "make lint")
	if !strings.Contains(read(t, filepath.Join(sd, jobDir, "cgroup.procs")), "1003") {
		t.Fatalf("the job was not moved: %q", read(t, filepath.Join(sd, jobDir, "cgroup.procs")))
	}
	fakeProc(t, proc, 1004, 1001, "/bin/zsh", "-c", "npm test")
	write(t, filepath.Join(sd, CLIDir, "cgroup.procs"), "1001\n1004\n")
	g.FreezeUndeclared("t_a", []Root{{PID: 1004}})
	for _, c := range []struct{ dir, want string }{{sd, "0"}, {filepath.Join(sd, CLIDir), "0"}, {filepath.Join(sd, jobDir), "1"}, {filepath.Join(sd, undeclaredDir), "1"}} {
		if got := read(t, filepath.Join(c.dir, oomGroupFile)); got != c.want {
			t.Errorf("%s: memory.oom.group=%s, want %s", strings.TrimPrefix(c.dir, o.FS), got, c.want)
		}
	}
}

// (2) The kernel ends job/ (or undeclared/ whole) for a victim there, under a
// global OOM and under the scope's own; a victim in cli/ dies alone.
func TestOOMGroupKernelKillsOnlyTheJob(t *testing.T) {
	t.Parallel()
	o, _, sd := oomTree(t)
	write(t, filepath.Join(sd, jobDir, oomGroupFile), "1")
	write(t, filepath.Join(sd, undeclaredDir, oomGroupFile), "1")
	root := o.FS
	for _, c := range []struct{ victim, domain, want string }{
		{filepath.Join(sd, jobDir), root, filepath.Join(sd, jobDir)},                     // global OOM
		{filepath.Join(sd, jobDir), sd, filepath.Join(sd, jobDir)},                       // the scope's memory.max
		{filepath.Join(sd, undeclaredDir, "u1"), root, filepath.Join(sd, undeclaredDir)}, // all of its units
		{filepath.Join(sd, CLIDir), root, ""},                                            // one process: the largest, the heavy one
	} {
		if got := kernelOOMGroup(c.victim, c.domain); got != c.want {
			t.Errorf("victim %s: the kernel ends %q, want %q", strings.TrimPrefix(c.victim, root), strings.TrimPrefix(got, root), strings.TrimPrefix(c.want, root))
		}
	}
	// The old layout for contrast: the group on the scope takes the agent too.
	write(t, filepath.Join(sd, oomGroupFile), "1")
	if got := kernelOOMGroup(filepath.Join(sd, jobDir), root); got != sd {
		t.Fatalf("with the group on the scope the kernel ends %s", got)
	}
}

// (3) oomd's candidates under the slice: each thread's cli/, job/ and
// undeclared/ (never its units u*/, the small leaves of 18 Nov), and never
// fyrd.
func TestOOMGroupOomdCandidates(t *testing.T) {
	t.Parallel()
	o, _, sd := oomTree(t)
	write(t, filepath.Join(sd, jobDir, oomGroupFile), "1")
	write(t, filepath.Join(sd, undeclaredDir, oomGroupFile), "1")
	var names []string
	for _, c := range oomdCandidates(t, filepath.Join(o.FS, slice)) {
		names = append(names, strings.TrimPrefix(c, filepath.Join(o.FS, slice)+"/"))
	}
	want := []string{"fyr-agent-t_a.scope/cli", "fyr-agent-t_a.scope/job", "fyr-agent-t_a.scope/undeclared", "fyr-agent-t_b.scope/cli"}
	if !slices.Equal(names, want) {
		t.Fatalf("candidates %v, want %v", names, want)
	}
}

type oomHeard struct {
	mu sync.Mutex
	k  []OOMKill
}

func (h *oomHeard) add(k OOMKill) { h.mu.Lock(); h.k = append(h.k, k); h.mu.Unlock() }
func (h *oomHeard) all() []OOMKill {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.k)
}

// (2) fyrd sees oom_group_kill in job/'s memory.events and reports it once,
// with the class and its learned peak; a count from before fyrd started is
// not told again.
func TestOOMGroupKillOfTheJobIsReportedOnce(t *testing.T) {
	t.Parallel()
	_, tr, sd := oomTree(t)
	write(t, filepath.Join(sd, undeclaredDir, "memory.events"), "oom 3\noom_kill 1\noom_group_kill 1\n") // before this fyrd
	h := &oomHeard{}
	g := &JobGroups{Tree: tr, OOMKilled: h.add, Size: func(th string, und bool) resource.JobSize {
		if und {
			return resource.JobSize{Class: "npm test", Peak: 2 << 30}
		}
		return resource.JobSize{Class: "lint", Peak: 3 << 30}
	}}
	g.Tick(nil)
	if got := h.all(); len(got) != 0 {
		t.Fatalf("an old count was told: %+v", got)
	}
	write(t, filepath.Join(sd, jobDir, "memory.events"), "oom 1\noom_kill 1\noom_group_kill 1\n")
	write(t, filepath.Join(sd, jobDir, "memory.peak"), "2684354560\n")
	g.Tick(nil)
	g.Tick(nil)
	got := h.all()
	if len(got) != 1 {
		t.Fatalf("reports %+v", got)
	}
	if k := got[0]; k.Thread != "t_a" || k.Group != "job" || k.By != "kernel" || k.Class != "lint" || k.Peak != 3<<30 || k.Reached != 2684354560 || k.Ended != 0 {
		t.Fatalf("report %+v", k)
	}
	// The agent's cli/ is untouched.
	if read(t, filepath.Join(sd, CLIDir, "cgroup.procs")) != "1001" {
		t.Fatal("cli/ changed")
	}
}

// A job/ fyrd makes and the kernel empties before the next tick is told:
// its baseline is 0, not what the first read finds.
func TestOOMGroupKillOfANewJobIsTold(t *testing.T) {
	t.Parallel()
	_, tr, sd := oomTree(t)
	h := &oomHeard{}
	g := &JobGroups{Tree: tr, OOMKilled: h.add}
	g.Tick(nil)
	os.RemoveAll(filepath.Join(sd, jobDir))
	write(t, filepath.Join(sd, jobDir, oomGroupFile), "0")
	g.made(filepath.Join(sd, jobDir))
	write(t, filepath.Join(sd, jobDir, "memory.events"), "oom_group_kill 1\n")
	g.Tick(nil)
	if got := h.all(); len(got) != 1 || got[0].Group != "job" {
		t.Fatalf("reports %+v", got)
	}
}

// (3) oomd ends a thread's cli/: fyrd ends that scope's job/ and undeclared/
// at once and reports it; another thread is untouched. oomd's kill of job/
// alone is told to the agent like the kernel's.
func TestOOMGroupOomdKillOfTheAgentEndsItsWork(t *testing.T) {
	t.Parallel()
	o, tr, sd := oomTree(t)
	write(t, filepath.Join(sd, jobDir, "cgroup.procs"), "1002\n1003\n")
	bd := filepath.Join(o.FS, slice, "fyr-agent-t_b.scope")
	write(t, filepath.Join(bd, jobDir, "cgroup.procs"), "2002\n")
	var mu sync.Mutex
	ooms := map[string]uint64{}
	h := &oomHeard{}
	g := &JobGroups{Tree: tr, OOMKilled: h.add, oomdOoms: func(d string) uint64 { mu.Lock(); defer mu.Unlock(); return ooms[d] }}
	g.Tick(nil)
	mu.Lock()
	ooms[filepath.Join(sd, CLIDir)] = 1
	mu.Unlock()
	write(t, filepath.Join(sd, CLIDir, "cgroup.procs"), "")
	g.Tick(nil)
	for _, d := range []string{jobDir, undeclaredDir} {
		if read(t, filepath.Join(sd, d, "cgroup.kill")) != "1" {
			t.Errorf("%s/ of the thread oomd ended still runs", d)
		}
	}
	if _, err := os.Stat(filepath.Join(bd, jobDir, "cgroup.kill")); err == nil {
		t.Error("another thread's job was ended")
	}
	got := h.all()
	if len(got) != 1 || got[0].Group != "cli" || got[0].By != "oomd" || got[0].Ended != 3 || got[0].Thread != "t_a" {
		t.Fatalf("reports %+v", got)
	}
	// oomd ends t_b's job alone: its agent is told, nothing else is ended.
	mu.Lock()
	ooms[filepath.Join(bd, jobDir)] = 1
	mu.Unlock()
	g.Tick(nil)
	got = h.all()
	if len(got) != 2 || got[1].Thread != "t_b" || got[1].Group != "job" || got[1].By != "oomd" || got[1].Ended != 0 {
		t.Fatalf("reports %+v", got)
	}
	if _, err := os.Stat(filepath.Join(bd, CLIDir, "cgroup.kill")); err == nil {
		t.Error("t_b's agent was ended")
	}
}

// (4) The probe: a scope that comes up with memory.oom.group=1 (a module or
// a systemd that ignores OOMPolicy=continue) is logged, since a job's OOM
// would then take its agent.
func TestOOMGroupProbeWarnsOnAGroupedScope(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		group string
		warn  bool
	}{{"0", false}, {"1", true}} {
		o, l, _ := scopeFS(t, false)
		o.ScopeProbe = func(prefix []string) (string, string, error) {
			unit := strings.TrimPrefix(prefix[slices.IndexFunc(prefix, func(a string) bool { return strings.HasPrefix(a, "--unit=") })], "--unit=")
			return "/" + slice + "/" + unit, c.group, nil
		}
		if tr := Setup(o); tr == nil || tr.Layout() != LayoutScope {
			t.Fatal("no scope layout")
		}
		log := strings.Join(l.lines, "\n")
		if got := strings.Contains(log, "takes its agent too"); got != c.warn {
			t.Errorf("group %s: warned %t: %s", c.group, got, log)
		}
		if !strings.Contains(log, "memory.oom.group on job/ and undeclared/, not the scope") {
			t.Errorf("start line: %s", log)
		}
	}
}
