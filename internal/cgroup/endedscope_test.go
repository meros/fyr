// a scope that ended is left alone, and a new scope of
// a thread gets its limit whatever the last one held.
package cgroup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// scopeTree is a scope layout tree with testBudget, its log and its
// systemctl calls.
func scopeTree(t *testing.T) (*Tree, string, *callLog, *[]string) {
	t.Helper()
	o, _, calls := scopeFS(t, false)
	agents := filepath.Join(o.FS, slice)
	write(t, filepath.Join(agents, "memory.high"), strconv.FormatUint(testBudget, 10))
	tr := Setup(o)
	if tr == nil || tr.Layout() != LayoutScope {
		t.Fatal("no scope layout")
	}
	lines := &[]string{}
	tr.Logf = func(f string, a ...any) { *lines = append(*lines, fmt.Sprintf(f, a...)) }
	return tr, agents, calls, lines
}

// runScope makes a scope directory with a process in it.
func runScope(t *testing.T, dir string, mem uint64) {
	t.Helper()
	write(t, filepath.Join(dir, "cgroup.procs"), "10\n")
	write(t, filepath.Join(dir, "cgroup.events"), "populated 1\nfrozen 0\n")
	useMem(t, dir, mem)
}

func endScope(t *testing.T, dir string) {
	t.Helper()
	write(t, filepath.Join(dir, "cgroup.procs"), "")
	write(t, filepath.Join(dir, "cgroup.events"), "populated 0\nfrozen 0\n")
}

func highCalls(calls []string, unit string) []string {
	return withWord(withWord(calls, unit+" "), "MemoryHigh=")
}

// systemd removes an ended scope's cli/ and then the scope. A cli/ made again
// between the two keeps the directory for good: its unit is gone, and its
// parent is root's.
func TestBudgetEndedScopeGetsNoNewCLI(t *testing.T) {
	t.Parallel()
	tr, agents, _, lines := scopeTree(t)
	ended, running := filepath.Join(agents, "fyr-agent-t_a.scope"), filepath.Join(agents, "fyr-agent-t_b.scope")
	runScope(t, ended, 1)
	endScope(t, ended)
	runScope(t, running, 1)
	tr.SplitThreads()
	if pathExists(filepath.Join(ended, CLIDir)) {
		t.Fatal("cli/ made in a scope with no process")
	}
	if !pathExists(filepath.Join(running, CLIDir)) {
		t.Fatal("no cli/ in a scope that runs")
	}
	if len(*lines) != 0 {
		t.Fatalf("%q", *lines)
	}
}

func TestBudgetEndedScopeIsNotLimited(t *testing.T) {
	t.Parallel()
	tr, agents, calls, lines := scopeTree(t)
	left := filepath.Join(agents, "fyr-agent-t_a.scope")
	runScope(t, left, 100)
	endScope(t, left)
	runScope(t, filepath.Join(agents, "fyr-agent-t_b.scope"), 100)
	runScope(t, filepath.Join(agents, "fyr-agent-t_c.scope"), 100)
	tr.ApplyThreadBudget(nil)
	if got := highCalls(calls.all(), "fyr-agent-t_a.scope"); len(got) != 0 {
		t.Fatalf("an empty cgroup was limited: %q (%q)", got, *lines)
	}
	// The one that ended does not divide the share either.
	if got := highCalls(calls.all(), "fyr-agent-t_b.scope"); len(got) != 1 || !strings.HasSuffix(got[0], "="+pages(testBudget/2)) {
		t.Fatalf("t_b %q", got)
	}
}

// A slot holder whose new scope is still to come divides the share.
func TestBudgetEndedScopeOfASlotHolderStillCounts(t *testing.T) {
	t.Parallel()
	tr, agents, calls, _ := scopeTree(t)
	left := filepath.Join(agents, "fyr-agent-t_a.scope")
	runScope(t, left, 1)
	endScope(t, left)
	runScope(t, filepath.Join(agents, "fyr-agent-t_b.scope"), 100)
	tr.ApplyThreadBudget(map[string]bool{"t_a": true})
	if got := highCalls(calls.all(), "fyr-agent-t_b.scope"); len(got) != 1 || !strings.HasSuffix(got[0], "="+pages(testBudget/2)) {
		t.Fatalf("t_b %q", got)
	}
}

// The share is the same before and after, so only the cgroup tells that the
// new scope has no limit yet. Both a scope beside a leftover (.1) and one of
// the same name that came between two ticks.
func TestBudgetANewScopeGetsItsLimitThoughTheShareIsTheSame(t *testing.T) {
	t.Parallel()
	for _, next := range []string{"fyr-agent-t_a.1.scope", "fyr-agent-t_a.scope"} {
		t.Run(next, func(t *testing.T) {
			t.Parallel()
			tr, agents, calls, lines := scopeTree(t)
			old := filepath.Join(agents, "fyr-agent-t_a.scope")
			runScope(t, old, 100)
			runScope(t, filepath.Join(agents, "fyr-agent-t_b.scope"), 100)
			tr.ApplyThreadBudget(nil)
			if got := highCalls(calls.all(), "fyr-agent-t_a.scope"); len(got) != 1 {
				t.Fatalf("first scope: %q", got)
			}
			endScope(t, old)
			if filepath.Base(old) == next { // kept elsewhere, so the inode is not used again
				if err := os.Rename(old, filepath.Join(t.TempDir(), "gone")); err != nil {
					t.Fatal(err)
				}
			}
			runScope(t, filepath.Join(agents, next), 100)
			calls.reset()
			tr.ApplyThreadBudget(nil)
			if got := highCalls(calls.all(), next); len(got) != 1 || !strings.HasSuffix(got[0], "="+pages(testBudget/2)) {
				t.Fatalf("the new scope runs without its limit: %q (%q)", got, *lines)
			}
			calls.reset()
			tr.ApplyThreadBudget(nil)
			if got := highCalls(calls.all(), next); len(got) != 0 {
				t.Fatalf("written again: %q", got)
			}
		})
	}
}

// A cap and a limit that both fail do not take turns in the log.
func TestBudgetACapAndALimitThatFailAreLoggedOnceEach(t *testing.T) {
	t.Parallel()
	tr, agents, _, lines := scopeTree(t)
	runScope(t, filepath.Join(agents, "fyr-agent-t_a.scope"), 900)
	runScope(t, filepath.Join(agents, "fyr-agent-t_b.scope"), 100)
	write(t, filepath.Join(agents, "memory.swap.max"), mib(1000))
	write(t, filepath.Join(agents, "memory.swap.current"), mib(950))
	tr.sc.exec = func(string, ...string) error { return errors.New("no") }
	for range 3 {
		tr.ApplyThreadBudget(nil)
	}
	for _, w := range []string{"could not cap thread=t_a", "could not limit thread=t_a"} {
		if got := withWord(*lines, w); len(got) != 1 {
			t.Fatalf("%s: %q", w, *lines)
		}
	}
}

// A write that keeps failing is tried at each tick and logged once, and again
// after it worked in between.
func TestBudgetAFailureIsLoggedOnceAndTriedAgain(t *testing.T) {
	t.Parallel()
	tr, agents, _, lines := scopeTree(t)
	runScope(t, filepath.Join(agents, "fyr-agent-t_a.scope"), 100)
	runScope(t, filepath.Join(agents, "fyr-agent-t_b.scope"), 100)
	fail, tries := true, 0
	tr.sc.exec = func(_ string, args ...string) error {
		if !strings.Contains(strings.Join(args, " "), "fyr-agent-t_a.scope MemoryHigh=") {
			return nil
		}
		tries++
		if fail {
			return errors.New("Unit not found.")
		}
		return nil
	}
	for range 3 {
		tr.ApplyThreadBudget(nil)
	}
	if got := withWord(*lines, "could not limit thread=t_a"); len(got) != 1 || tries != 3 {
		t.Fatalf("%d lines, %d tries: %q", len(got), tries, *lines)
	}
	fail = false
	tr.ApplyThreadBudget(nil)
	if got := withWord(*lines, "budget limit thread=t_a"); len(got) != 1 {
		t.Fatalf("not limited once it works: %q", *lines)
	}
	fail = true
	useMem(t, filepath.Join(agents, "fyr-agent-t_b.scope"), 1) // one active: the limit changes
	tr.ApplyThreadBudget(nil)
	if got := withWord(*lines, "could not limit thread=t_a"); len(got) != 2 {
		t.Fatalf("a new failure is not logged: %q", *lines)
	}
}
