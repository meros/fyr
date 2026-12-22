package cgroup

// V0.176: leftover processes. These tests start real processes (a fake CLI
// with a child, orphans whose parent exited, a `timeout` orphan) and list
// their pids in a scratch cgroupfs in a temp dir; the live tree is never read
// or written. /proc is the real one, so ppid, start time and argv are real.

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/procfs"
)

func needLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
}

// startCLI starts a fake CLI: a shell that keeps one child (sleep) and waits.
func startCLI(t *testing.T) (cli, child int) {
	t.Helper()
	cmd := exec.Command("sh", "-c", "sleep 300 & echo $!; wait")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, _ := bufio.NewReader(out).ReadString('\n')
	child, _ = strconv.Atoi(strings.TrimSpace(line))
	t.Cleanup(func() { kill(child) })
	return cmd.Process.Pid, child
}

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

func alive(pid int) bool {
	st, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	s := string(st)
	i := strings.LastIndexByte(s, ')')
	return i > 0 && !strings.HasPrefix(strings.TrimSpace(s[i+1:]), "Z")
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

func putProcs(t *testing.T, dir string, ps ...int) {
	t.Helper()
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(strconv.Itoa(p) + "\n")
	}
	write(t, filepath.Join(dir, "cgroup.procs"), b.String())
}
