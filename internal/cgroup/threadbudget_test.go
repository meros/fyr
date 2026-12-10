// Decision 0032 slice 3 as V0.thread-share enforces it: each thread's
// memory.high is a share of the agents' budget that floats with the active
// threads, a slot adds its job's limit, and while the agents' swap is full a
// thread over its share is capped where it stands.
package cgroup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testBudget = uint64(1000) << 20

// shareConfig is a config.json "cgroups" that still names the removed share.
const shareConfig = `{"enable":true,"agentsMemoryHigh":"1048576000","threadMemoryHighPercent":12}`

func mib(n uint64) string { return strconv.FormatUint(n<<20, 10) }

// pages is n bytes rounded down to a page, as a control file holds it.
func pages(n uint64) string {
	p := uint64(os.Getpagesize())
	return strconv.FormatUint(n/p*p, 10)
}

// useMem gives a thread cgroup its memory now, all of it working.
func useMem(t *testing.T, d string, n uint64) {
	t.Helper()
	write(t, filepath.Join(d, "memory.current"), mib(n))
	write(t, filepath.Join(d, "memory.stat"), "inactive_file 0\npgmajfault 100\n")
}

// fileOf reads a control file, "max" when it is missing.
func fileOf(d, f string) string { return readValue(filepath.Join(d, f)) }

func budgetOptions(t *testing.T) (Options, *logs) {
	t.Helper()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	var b Budget
	if err := json.Unmarshal([]byte(shareConfig), &b); err != nil {
		t.Fatal(err)
	}
	o.Budget = b
	return o, l
}

// budgetLog is a tree whose clock and log lines the test holds, with the
// cgroups of the named threads.
func budgetLog(t *testing.T, names ...string) (*Tree, []string, *[]string, *time.Time) {
	t.Helper()
	o, _ := budgetOptions(t)
	tr := Setup(o)
	if tr == nil {
		t.Fatal("no tree")
	}
	var ds []string
	for _, n := range names {
		ds = append(ds, threadOf(tr, n))
	}
	lines, now := &[]string{}, &time.Time{}
	*now = time.Unix(1_800_000_000, 0)
	tr.logf = func(f string, a ...any) { *lines = append(*lines, fmt.Sprintf(f, a...)) }
	tr.budgetNow = func() time.Time { return *now }
	return tr, ds, lines, now
}

func withWord(lines []string, word string) []string {
	var out []string
	for _, l := range lines {
		if strings.Contains(l, word) {
			out = append(out, l)
		}
	}
	return out
}

// V0.share-shadow, V0.thread-share: a config that still names
// threadMemoryHighPercent starts fyrd, with one line that it is ignored.
func TestShareShadowTheRemovedSettingIsIgnoredWithOneLine(t *testing.T) {
	t.Parallel()
	o, l := budgetOptions(t)
	if Setup(o) == nil {
		t.Fatalf("no tree: %q", l.lines)
	}
	if got := withWord(l.lines, "threadMemoryHighPercent"); len(got) != 1 || !strings.Contains(got[0], "ignored") {
		t.Fatalf("%q", got)
	}
}

func TestThreadShareFloatsWithTheActiveThreadsAndKeepsAFloor(t *testing.T) {
	t.Parallel()
	b := testBudget
	for _, c := range []struct {
		active int
		want   uint64
	}{{0, b / 4}, {1, 0}, {2, b / 2}, {3, b / 3}, {4, b / 4}, {8, b / 4}} {
		if got := ThreadShare(b, c.active); got != c.want {
			t.Errorf("active %d: %d, want %d", c.active, got, c.want)
		}
	}
	if ThreadShare(0, 3) != 0 {
		t.Fatal("no budget, no share")
	}
}

// V0.thread-share (1): two active threads get half the budget each; an idle
// one does not count, and is limited the same. Alone, a thread has no limit.
func TestThreadShareLimitsEachThreadToItsShare(t *testing.T) {
	t.Parallel()
	tr, ds, lines, now := budgetLog(t, "t_a", "t_b", "t_c")
	useMem(t, ds[0], 600)
	useMem(t, ds[1], 300)
	useMem(t, ds[2], 10)
	write(t, filepath.Join(ds[0], "memory.events"), "low 0\nhigh 5\nmax 0\n")
	write(t, filepath.Join(ds[0], "memory.pressure"), "some avg10=40.00 avg60=0 avg300=0 total=1\nfull avg10=20.00 avg60=0 avg300=0 total=1\n")
	tr.ApplyThreadBudget(nil)
	half := pages(testBudget / 2)
	for _, d := range ds {
		if got := fileOf(d, "memory.high"); got != half {
			t.Fatalf("%s: memory.high %s, want %s", d, got, half)
		}
	}
	if got := withWord(*lines, "budget limit"); len(got) != 3 || !strings.Contains(got[0], "why=share") || !strings.Contains(got[0], "active=2") || !strings.Contains(got[0], "high=500MB was=max") {
		t.Fatalf("%q", got)
	}
	over := withWord(*lines, "budget over")
	if len(over) != 1 {
		t.Fatalf("%q", over)
	}
	for _, w := range []string{"thread=t_a", "why=share", "working=600MB", "limit=500MB", "psi_some=40", "psi_full=20"} {
		if !strings.Contains(over[0], w) {
			t.Fatalf("no %s in %q", w, over[0])
		}
	}
	if s := withWord(*lines, "budget summary"); len(s) != 1 || !strings.Contains(s[0], "over=1") || !strings.Contains(s[0], "limited=3") {
		t.Fatalf("%q", s)
	}
	// Nothing changed: nothing is written or said again within the minute.
	tr.ApplyThreadBudget(nil)
	if got := withWord(*lines, "budget limit"); len(got) != 3 {
		t.Fatalf("%q", got)
	}
	if got := withWord(*lines, "budget over"); len(got) != 1 {
		t.Fatalf("%q", got)
	}
	// A minute on, the over line counts the high events since the last.
	*now = now.Add(time.Minute)
	write(t, filepath.Join(ds[0], "memory.events"), "low 0\nhigh 9\nmax 0\n")
	tr.ApplyThreadBudget(nil)
	if got := withWord(*lines, "budget over"); len(got) != 2 || !strings.Contains(got[1], "high_events=+4") {
		t.Fatalf("%q", got)
	}
	// t_b goes idle: t_a is alone and has the whole budget.
	useMem(t, ds[1], 10)
	tr.ApplyThreadBudget(nil)
	if got := fileOf(ds[0], "memory.high"); got != "max" {
		t.Fatalf("alone: %s", got)
	}
}

// V0.thread-share (2): a slot holder gets its job's own limit on top of the
// share; a job with no limit, or none moved yet, leaves the thread none.
func TestThreadShareASlotAddsItsJobsLimit(t *testing.T) {
	t.Parallel()
	tr, ds, _, _ := budgetLog(t, "t_a", "t_b", "t_c", "t_d")
	for _, d := range ds {
		useMem(t, d, 100)
	}
	write(t, filepath.Join(ds[0], jobDir, "memory.high"), mib(200))
	write(t, filepath.Join(ds[1], jobDir, "memory.high"), "max")
	tr.ApplyThreadBudget(map[string]bool{"t_a": true, "t_b": true, "t_c": true})
	quarter := testBudget / 4
	if got := fileOf(ds[0], "memory.high"); got != pages(quarter+200<<20) {
		t.Fatalf("slot with a limited job: %s", got)
	}
	if got := fileOf(ds[1], "memory.high"); got != "max" {
		t.Fatalf("slot with an unlimited job: %s", got)
	}
	if got := fileOf(ds[2], "memory.high"); got != "max" {
		t.Fatalf("slot with no job cgroup yet: %s", got)
	}
	if got := fileOf(ds[3], "memory.high"); got != pages(quarter) {
		t.Fatalf("no slot: %s", got)
	}
}

// V0.thread-share (3): while the agents' swap is full a thread over its share
// trades memory.high for a memory.max where it stands; a thread under its
// share keeps its limit; the cap goes once the swap is below 80 %.
func TestThreadShareCapsAThreadOverItsShareWhileSwapIsFull(t *testing.T) {
	t.Parallel()
	tr, ds, lines, now := budgetLog(t, "t_a", "t_b")
	agents := filepath.Join(tr.root, "agents")
	useMem(t, ds[0], 900)
	useMem(t, ds[1], 100)
	write(t, filepath.Join(agents, "memory.swap.max"), mib(1000))
	write(t, filepath.Join(agents, "memory.swap.current"), mib(950))
	tr.ApplyThreadBudget(nil)
	capAt := pages(900<<20 + testBudget*capMarginPercent/100)
	if got := fileOf(ds[0], "memory.max"); got != capAt {
		t.Fatalf("memory.max %s, want %s", got, capAt)
	}
	if got := fileOf(ds[0], "memory.high"); got != "max" {
		t.Fatalf("a capped thread keeps memory.high %s", got)
	}
	if got := fileOf(ds[1], "memory.high"); got != pages(testBudget/2) {
		t.Fatalf("t_b: %s", got)
	}
	if got := fileOf(ds[1], "memory.max"); got != "max" {
		t.Fatalf("t_b is capped: %s", got)
	}
	if got := withWord(*lines, "budget capped"); len(got) != 1 || !strings.Contains(got[0], "thread=t_a") {
		t.Fatalf("%q", got)
	}
	if s := withWord(*lines, "budget summary"); len(s) != 1 || !strings.Contains(s[0], "capped=1") {
		t.Fatalf("%q", s)
	}
	// The cap stays where it was set while the thread grows, and a swap
	// between 80 and 90 % keeps it.
	*now = now.Add(time.Minute)
	useMem(t, ds[0], 920)
	write(t, filepath.Join(agents, "memory.swap.current"), mib(850))
	tr.ApplyThreadBudget(nil)
	if got := fileOf(ds[0], "memory.max"); got != capAt {
		t.Fatalf("moved: %s", got)
	}
	*now = now.Add(time.Minute)
	write(t, filepath.Join(agents, "memory.swap.current"), mib(700))
	tr.ApplyThreadBudget(nil)
	if got := fileOf(ds[0], "memory.max"); got != "max" {
		t.Fatalf("still capped: %s", got)
	}
	if got := fileOf(ds[0], "memory.high"); got != pages(testBudget/2) {
		t.Fatalf("limit not back: %s", got)
	}
	if got := withWord(*lines, "budget uncapped"); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

// V0.thread-share: a cap from before fyrd restarted is taken over, and goes
// when the swap has room.
func TestThreadShareTakesOverACapAfterARestart(t *testing.T) {
	t.Parallel()
	tr, ds, lines, _ := budgetLog(t, "t_a", "t_b")
	useMem(t, ds[0], 600)
	useMem(t, ds[1], 600)
	write(t, filepath.Join(ds[0], "memory.max"), mib(700))
	tr.ApplyThreadBudget(nil)
	if got := fileOf(ds[0], "memory.max"); got != "max" {
		t.Fatalf("old cap kept: %s", got)
	}
	if got := withWord(*lines, "budget uncapped"); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

func TestThreadShareFileCacheDoesNotCountAsOver(t *testing.T) {
	t.Parallel()
	tr, ds, lines, _ := budgetLog(t, "t_a", "t_b", "t_c", "t_d", "t_e")
	for _, d := range ds {
		useMem(t, d, 100)
	}
	write(t, filepath.Join(ds[0], "memory.current"), mib(400))
	write(t, filepath.Join(ds[0], "memory.stat"), "inactive_file "+mib(250)+"\n")
	tr.ApplyThreadBudget(nil)
	if got := withWord(*lines, "budget over"); len(got) != 0 {
		t.Fatalf("%q", got)
	}
}

func TestThreadShareTheDeployAndTheProbeAreLeftAlone(t *testing.T) {
	t.Parallel()
	tr, _, lines, _ := budgetLog(t, "t_a", "t_b")
	agents := filepath.Join(tr.root, "agents")
	for _, n := range []string{DeployDir, "probe"} {
		useMem(t, filepath.Join(agents, n), 900)
	}
	tr.ApplyThreadBudget(nil)
	for _, n := range []string{DeployDir, "probe"} {
		if got := fileOf(filepath.Join(agents, n), "memory.high"); got != "max" {
			t.Fatalf("%s limited: %s", n, got)
		}
	}
	if got := withWord(*lines, "budget over"); len(got) != 0 {
		t.Fatalf("%q", got)
	}
}

// V0.thread-share: in the scope layout the limit and the cap go through
// systemctl set-property on the thread's scope.
func TestThreadShareSetsAScopesLimitThroughSystemd(t *testing.T) {
	t.Parallel()
	o, _, calls := scopeFS(t, false)
	write(t, filepath.Join(o.FS, slice, "memory.high"), strconv.FormatUint(testBudget, 10))
	write(t, filepath.Join(o.FS, slice, "memory.swap.max"), mib(1000))
	write(t, filepath.Join(o.FS, slice, "memory.swap.current"), mib(950))
	tr := Setup(o)
	for i, n := range []string{"t_a", "t_b"} {
		tr.Launch(n)
		scope := filepath.Join(o.FS, slice, "fyr-agent-"+n+".scope")
		write(t, filepath.Join(scope, "cgroup.procs"), strconv.Itoa(10+i)+"\n")
		useMem(t, scope, []uint64{900, 100}[i])
	}
	tr.ApplyThreadBudget(nil)
	var high, maxes []string
	for _, c := range *calls {
		if strings.Contains(c, "MemoryHigh=") {
			high = append(high, c)
		}
		if strings.Contains(c, "MemoryMax=") {
			maxes = append(maxes, c)
		}
	}
	if len(high) != 1 || !strings.Contains(high[0], "fyr-agent-t_b.scope MemoryHigh="+pages(testBudget/2)) {
		t.Fatalf("high %q", high)
	}
	if len(maxes) != 1 || !strings.Contains(maxes[0], "fyr-agent-t_a.scope MemoryMax=") || !strings.Contains(maxes[0], "--runtime") {
		t.Fatalf("max %q", maxes)
	}
}

// V0.no-budget-bounds: with the agents' memory.high and memory.max lifted to
// max (a runtime set-property on the slice), the thread share and the cap
// while the swap is full still hold, sized from MemoryShare of the RAM as the
// guard's capacity is: before, a budget of 0 left every thread unlimited, the
// swap valve lifted every job's limit, and the host reached the global OOM.
func TestNoBudgetBoundsAThreadIsCappedWithTheSlicesLimitLifted(t *testing.T) {
	t.Parallel()
	tr, ds, lines, _ := budgetLog(t, "t_a", "t_b")
	agents := filepath.Join(tr.root, "agents")
	write(t, filepath.Join(agents, "memory.high"), "max")
	write(t, filepath.Join(agents, "memory.max"), "max")
	proc := t.TempDir()
	ram := uint64(1250) // MiB: MemoryShare (0.8) of it is testBudget
	write(t, filepath.Join(proc, "meminfo"), fmt.Sprintf("MemTotal: %d kB\nMemAvailable: 1 kB\n", ram<<10))
	tr.proc = proc
	useMem(t, ds[0], 900)
	useMem(t, ds[1], 100)
	write(t, filepath.Join(agents, "memory.swap.max"), mib(1000))
	write(t, filepath.Join(agents, "memory.swap.current"), mib(950))
	tr.ApplyThreadBudget(nil)
	budget := uint64(float64(ram<<20) * MemoryShare)
	capAt := pages(900<<20 + budget*capMarginPercent/100)
	if got := fileOf(ds[0], "memory.max"); got != capAt {
		t.Fatalf("t_a over its share with the swap full: memory.max %s, want %s (%q)", got, capAt, *lines)
	}
	if got := fileOf(ds[1], "memory.high"); got != pages(budget/2) {
		t.Fatalf("t_b: memory.high %s, want its share %s", got, pages(budget/2))
	}
}

// V0.no-budget-bounds: the start line says that the agents have no memory
// limit and what fyrd sizes their bounds from instead.
func TestNoBudgetBoundsTheStartLineNamesTheFallback(t *testing.T) {
	t.Parallel()
	dir, proc := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "memory.high"), "max")
	write(t, filepath.Join(dir, "memory.max"), "max")
	write(t, filepath.Join(proc, "meminfo"), "MemTotal: 10485760 kB\nSwapTotal: 0 kB\n")
	if got := budgetLine(dir, proc); !strings.Contains(got, "no memory limit on the agents: fyrd sizes their bounds from 80% of the RAM (8.0 GiB)") {
		t.Fatalf("%q", got)
	}
	write(t, filepath.Join(dir, "memory.max"), mib(1000))
	if got := budgetLine(dir, proc); strings.Contains(got, "no memory limit") {
		t.Fatalf("with a limit: %q", got)
	}
}
