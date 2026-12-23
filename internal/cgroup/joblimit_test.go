// decision 0036 (C): a job sizes itself. The CLI starts in the
// thread's cli/ leaf, so the thread's cgroup can enable cpu and memory for its
// children; a job moved into job/ or undeclared/ gets memory.high from its
// class's learned peak, lifted while the agents' swap is nearly full, and
// no cpu.max (V0.job-cpu-uncapped). The cgroupfs and /proc are plain directories.
package cgroup

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

func TestJL1TheCLIStartsInALeafAndTheThreadEnablesControllers(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := filepath.Join(o.FS, unit, "agents", "t_a")
	// An older fyrd started the CLI in the thread's own cgroup.
	write(t, filepath.Join(td, "cgroup.procs"), "10\n")
	cli := tr.Thread("t_a")
	if cli != filepath.Join(td, CLIDir) {
		t.Fatalf("start dir %q", cli)
	}
	if got := read(t, filepath.Join(cli, "cgroup.procs")); got != "10" {
		t.Fatalf("the old CLI was not moved into cli/: %q", got)
	}
	if got := read(t, filepath.Join(td, "cgroup.subtree_control")); got != controllers {
		t.Fatalf("subtree_control %q", got)
	}
	tr.Release("t_a")
	if _, err := os.Stat(cli); !os.IsNotExist(err) {
		t.Fatal("cli/ outlived the thread's last Release")
	}
}

func TestJL3AMovedJobGetsItsLimitsTheValveLiftsThemAndAHitRaisesItsClass(t *testing.T) {
	t.Parallel()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	agents := filepath.Join(o.FS, unit, "agents")
	write(t, filepath.Join(agents, "memory.current"), "1073741824\n")
	proc := t.TempDir()
	fakeProc(t, proc, 10, 1, "claude")
	fakeProc(t, proc, 20, 10, "/bin/zsh", "-c", "make test-go")
	write(t, filepath.Join(td, CLIDir, "cgroup.procs"), "10\n20\n")
	var raised []string
	g := &JobGroups{Tree: tr, Proc: proc, Cores: 8, // agents/cpu.max gives 4 of them
		Limit: guard.JobLimit, Size: func(thread string, undeclared bool) resource.JobSize {
			return resource.JobSize{Class: "fyr: make test-go", Peak: 1 << 30, Demand: 2, Known: true}
		},
		Raise: func(class string) { raised = append(raised, class) }}

	job := filepath.Join(td, JobDir)
	write(t, filepath.Join(job, "cpu.max"), "100000 100000") // the cap an older fyrd wrote
	g.Sync("t_a", "make test-go")
	if got := read(t, filepath.Join(job, "cgroup.procs")); got != "20" {
		t.Fatalf("job procs %q", got)
	}
	if got := read(t, filepath.Join(job, "memory.high")); got != "1342177280" {
		t.Fatalf("memory.high %q", got)
	}
	if got := read(t, filepath.Join(job, "cpu.max")); got != "max" {
		t.Fatalf("cpu.max %q: a job gets no CPU cap, and an older one is lifted", got)
	}
	if !l.has("guard: job limit thread=t_a cgroup=job class=\"fyr: make test-go\" high=1280MB cpu=max why=learned learned_peak=1024MB") {
		t.Fatalf("log %v", l.lines)
	}

	// The job hits its limit: the class's peak is raised once.
	write(t, filepath.Join(job, "memory.events"), "low 0\nhigh 7\nmax 0\noom 0\n")
	g.resize()
	g.resize()
	if len(raised) != 1 || raised[0] != "fyr: make test-go" || !l.has("guard: job limit hit thread=t_a") {
		t.Fatalf("raised %v log %v", raised, l.lines)
	}

	// The agents' swap is nearly full: the limits lift, and come back.
	write(t, filepath.Join(agents, "memory.swap.current"), "16G")
	g.resize()
	if read(t, filepath.Join(job, "memory.high")) != "max" || read(t, filepath.Join(job, "cpu.max")) != "max" {
		t.Fatal("not lifted")
	}
	write(t, filepath.Join(agents, "memory.swap.current"), "1G")
	g.resize()
	if read(t, filepath.Join(job, "memory.high")) != "1342177280" {
		t.Fatal("not back")
	}
	// The job ends: its cgroup and what was written go.
	write(t, filepath.Join(job, "cgroup.procs"), "")
	os.Remove(filepath.Join(job, "memory.events")) // the kernel's rmdir needs none of this
	g.End("t_a")
	if _, err := os.Stat(job); !os.IsNotExist(err) || len(g.sized) != 0 {
		t.Fatalf("left %v", g.sized)
	}
}

func (l *logs) has(prefix string) bool {
	for _, x := range l.lines {
		if strings.HasPrefix(x, prefix) {
			return true
		}
	}
	return false
}

func TestJL6TheCLIEnvironmentIsSharesOfTheHost(t *testing.T) {
	t.Parallel()
	env := JobEnv(resource.Capacity{CPU: 6, Memory: 12 << 30})
	if strings.Join(env, " ") != "GOMEMLIMIT=6144MiB PYTEST_XDIST_AUTO_NUM_WORKERS=3" {
		t.Fatalf("%v", env)
	}
	if Workers(resource.Capacity{CPU: 1}) != 1 || len(JobEnv(resource.Capacity{})) != 0 {
		t.Fatal("a small or unknown host")
	}
}

// In the scope layout the CLI starts in its scope's own cgroup (systemd-run --scope); the next tick moves it into
// the scope's cli/ leaf and enables cpu and memory for the scope's children, so its job gets limits there too.
func TestJL7AScopesCLIMovesToItsLeaf(t *testing.T) {
	t.Parallel()
	o, _, _ := scopeFS(t, false)
	tr := Setup(o)
	if tr == nil || tr.Layout() != LayoutScope {
		t.Fatal("not the scope layout")
	}
	tr.Launch("t_a")
	sc := filepath.Join(o.FS, slice, scopeUnit("t_a", 0))
	write(t, filepath.Join(sc, "cgroup.procs"), "10\n11\n") // the scope as systemd made it
	tr.SplitThreads()
	if got := read(t, filepath.Join(sc, CLIDir, "cgroup.procs")); got != "11" { // the fake file keeps the last write
		t.Fatalf("cli procs %q", got)
	}
	if got := read(t, filepath.Join(sc, "cgroup.subtree_control")); got != controllers {
		t.Fatalf("subtree_control %q", got)
	}
	proc := t.TempDir()
	fakeProc(t, proc, 11, 1, "claude")
	fakeProc(t, proc, 20, 11, "make", "test-go")
	write(t, filepath.Join(sc, "cgroup.procs"), "")
	write(t, filepath.Join(sc, CLIDir, "cgroup.procs"), "11\n20\n")
	g := &JobGroups{Tree: tr, Proc: proc, Limit: guard.JobLimit, Size: func(string, bool) resource.JobSize { return resource.JobSize{Peak: 1 << 30, Demand: 1, Known: true} }}
	g.Sync("t_a", "make test-go")
	if got := read(t, filepath.Join(sc, JobDir, "memory.high")); got != "1342177280" {
		t.Fatalf("job memory.high %q", got)
	}
}

// in the scope layout the agents are fyr-agents.slice, not fyr.service/agents/: the swap valve
// reads the slice's swap, so the limits lift when it is nearly full.
func TestJL8TheValveReadsTheAgentsSliceInTheScopeLayout(t *testing.T) {
	t.Parallel()
	o, l, _ := scopeFS(t, false)
	tr := Setup(o)
	tr.Launch("t_a")
	sc := filepath.Join(o.FS, slice, scopeUnit("t_a", 0))
	write(t, filepath.Join(sc, "cgroup.procs"), "11\n")
	tr.SplitThreads()
	proc := t.TempDir()
	fakeProc(t, proc, 11, 1, "claude")
	fakeProc(t, proc, 20, 11, "make", "test-go")
	write(t, filepath.Join(sc, "cgroup.procs"), "")
	write(t, filepath.Join(sc, CLIDir, "cgroup.procs"), "11\n20\n")
	agents := filepath.Join(o.FS, slice)
	write(t, filepath.Join(agents, "memory.swap.max"), "16G")
	write(t, filepath.Join(agents, "memory.swap.current"), "1G")
	g := &JobGroups{Tree: tr, Proc: proc, Limit: guard.JobLimit, Size: func(string, bool) resource.JobSize { return resource.JobSize{Peak: 1 << 30, Demand: 1, Known: true} }}
	g.Sync("t_a", "make test-go")
	job := filepath.Join(sc, JobDir)
	if got := read(t, filepath.Join(job, "memory.high")); got != "1342177280" {
		t.Fatalf("job memory.high %q", got)
	}
	write(t, filepath.Join(agents, "memory.swap.current"), "15G") // ≥ 90 % of 16G
	g.resize()
	if read(t, filepath.Join(job, "memory.high")) != "max" || !l.has("guard: job limit thread=t_a cgroup=job class=\"\" high=max cpu=max why=swap-full") {
		t.Fatalf("the valve did not open in the scope layout: memory.high %q log %v", read(t, filepath.Join(job, "memory.high")), l.lines)
	}
	write(t, filepath.Join(agents, "memory.swap.current"), "1G")
	g.resize()
	if got := read(t, filepath.Join(job, "memory.high")); got != "1342177280" {
		t.Fatalf("not back: %q", got)
	}
}

// an unknown class's memory.high is sized once, when the job is moved. Recomputed each tick from
// the agents' use, which counts the job itself, it shrank as the job grew and throttled it the harder the more it held.
func TestJL9AnUnknownJobKeepsItsFirstLimitAsItGrows(t *testing.T) {
	t.Parallel()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	agents := filepath.Join(o.FS, unit, "agents")
	write(t, filepath.Join(agents, "memory.current"), "1G") // budget 13G: min(12G free, 6.5G half)
	proc := t.TempDir()
	fakeProc(t, proc, 10, 1, "claude")
	fakeProc(t, proc, 20, 10, "make", "build")
	write(t, filepath.Join(td, CLIDir, "cgroup.procs"), "10\n20\n")
	g := &JobGroups{Tree: tr, Proc: proc, Limit: guard.JobLimit, Size: func(string, bool) resource.JobSize { return resource.JobSize{Class: "fyr: make build"} }}
	g.Sync("t_a", "make build")
	job := filepath.Join(td, JobDir)
	first := read(t, filepath.Join(job, "memory.high"))
	if first != strconv.FormatUint((13<<30)/2/uint64(os.Getpagesize())*uint64(os.Getpagesize()), 10) {
		t.Fatalf("first memory.high %q", first)
	}
	for _, used := range []string{"6G", "10G", "12G"} { // the job grows
		write(t, filepath.Join(agents, "memory.current"), used)
		g.resize()
		if got := read(t, filepath.Join(job, "memory.high")); got != first {
			t.Fatalf("at %s the limit moved to %q from %q", used, got, first)
		}
	}
	n := 0
	for _, x := range l.lines {
		if strings.HasPrefix(x, "guard: job limit thread=t_a") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d limit lines, want 1: %v", n, l.lines)
	}
	// The valve still lifts it, and it comes back to its first value.
	write(t, filepath.Join(agents, "memory.swap.current"), "16G")
	g.resize()
	if read(t, filepath.Join(job, "memory.high")) != "max" {
		t.Fatal("not lifted")
	}
	write(t, filepath.Join(agents, "memory.swap.current"), "1G")
	g.resize()
	if got := read(t, filepath.Join(job, "memory.high")); got != first {
		t.Fatalf("back to %q, want %q", got, first)
	}
}

// a job's budget with the agents' memory limits lifted
// is MemoryShare of the RAM, as the guard's capacity is, not 0 ("no-budget").
func TestNoBudgetBoundsJobBudgetFallsBackToTheRAMShare(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	if tr == nil {
		t.Fatal("no tree")
	}
	agents := tr.AgentsDir()
	write(t, filepath.Join(agents, "memory.high"), "max")
	write(t, filepath.Join(agents, "memory.max"), "max")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "meminfo"), "MemTotal: 10240000 kB\nMemAvailable: 1 kB\n")
	g := &JobGroups{Tree: tr, Proc: proc, Cores: 4}
	budget, _, _, _ := g.agentsNow()
	if want := uint64(float64(10240000<<10) * MemoryShare); budget != want {
		t.Fatalf("budget %d, want %d", budget, want)
	}
}

// a thread's reading counts the time its work was frozen
// (cgroup.stat.local frozen_usec), in the thread's cgroup or its job/ and
// undeclared/ leaves. A freeze of the thread freezes its leaves too, so the
// longest counts, not their sum. Throttled time shows as CPU stall and is
// not counted here.
func TestReadCgroupCountsFrozenTime(t *testing.T) {
	dir := t.TempDir()
	w := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(dir, "cpu.stat"), "usage_usec 9000000\nthrottled_usec 1000000\n")
	w(filepath.Join(dir, "cgroup.stat.local"), "frozen_usec 2000000\n")
	w(filepath.Join(dir, JobDir, "cpu.stat"), "usage_usec 8000000\nthrottled_usec 4000000\n")
	w(filepath.Join(dir, JobDir, "cgroup.stat.local"), "frozen_usec 3000000\n")
	w(filepath.Join(dir, undeclaredDir, "cgroup.stat.local"), "frozen_usec 500000\n")
	if r := ReadCgroup(dir); !r.HasCPU || r.Frozen != 3000000 {
		t.Fatalf("reading %+v: want the job's 3 s frozen", r)
	}
	if r := ReadCgroup(t.TempDir()); r.Frozen != 0 {
		t.Fatalf("a cgroup without the files froze %d", r.Frozen)
	}
}
