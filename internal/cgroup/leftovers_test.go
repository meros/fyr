package cgroup

// V0.176: leftover processes. These tests start real processes (a fake CLI
// with a child, orphans whose parent exited, a `timeout` orphan) and list
// their pids in a scratch cgroupfs in a temp dir; the live tree is never read
// or written. /proc is the real one, so ppid, start time and argv are real.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/procfs"
)

// orphan starts script's background job from a shell that exits at once, so
// the job is reparented away from the test: a real leftover. It returns the
// job's pid (the first line the script prints).
func orphan(t *testing.T, script string) int {
	t.Helper()
	out, err := exec.Command("sh", "-c", script+" >/dev/null 2>&1 & echo $!").Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	t.Cleanup(func() { killTree(pid) })
	prog := strings.Fields(script)[0]
	waitFor(t, func() bool { a := procfs.Argv("/proc", pid); return len(a) > 0 && a[0] == prog })
	return pid
}

func kill(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
}

func killTree(pid int) {
	for _, c := range childrenOf(pid) {
		killTree(c)
	}
	kill(pid)
}

func childrenOf(pid int) []int {
	b, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "task", strconv.Itoa(pid), "children"))
	var out []int
	for _, f := range strings.Fields(string(b)) {
		n, _ := strconv.Atoi(f)
		out = append(out, n)
	}
	return out
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

// scratch is a split tree in a temp dir with thread t_a's cgroup.
func scratch(t *testing.T) (*Tree, string) {
	t.Helper()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	if tr == nil {
		t.Fatal("no tree")
	}
	return tr, filepath.Join(o.FS, unit, "agents")
}
