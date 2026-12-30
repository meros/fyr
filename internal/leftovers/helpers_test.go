package leftovers

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/procfs"
)

type kv map[string]string

func needLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
}

// scratch is a split tree in a temp dir with thread t_a's cgroup.
func scratch(t *testing.T) (*cgroup.Tree, string) {
	t.Helper()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	if tr == nil {
		t.Fatal("no tree")
	}
	return tr, filepath.Join(o.FS, unit, "agents")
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
	// Its real command line: in exec the comm is already prog (V0.timeout-in-exec).
	waitFor(t, func() bool { a, full := procfs.ReadArgv("/proc", pid); return full && a[0] == prog })
	return pid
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

func childrenOf(pid int) []int {
	b, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "task", strconv.Itoa(pid), "children"))
	var out []int
	for _, f := range strings.Fields(string(b)) {
		n, _ := strconv.Atoi(f)
		out = append(out, n)
	}
	return out
}

func putProcs(t *testing.T, dir string, ps ...int) {
	t.Helper()
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(strconv.Itoa(p) + "\n")
	}
	write(t, filepath.Join(dir, "cgroup.procs"), b.String())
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

// fakeFS is a cgroupfs with the unit delegated: the controllers are there,
// the unit holds the launcher (111) and fyrd (the test's pid).
func fakeFS(t *testing.T, self string) (cgroup.Options, *logs) {
	t.Helper()
	dir := t.TempDir()
	fs := filepath.Join(dir, "cgroup")
	write(t, filepath.Join(fs, unit, "cgroup.controllers"), "cpuset cpu io memory pids\n")
	write(t, filepath.Join(fs, unit, "cgroup.procs"), fmt.Sprintf("111\n%d\n", os.Getpid()))
	write(t, filepath.Join(fs, unit, "cgroup.subtree_control"), "")
	selfFile := filepath.Join(dir, "self-cgroup")
	write(t, selfFile, self)
	l := &logs{}
	return cgroup.Options{
		Budget: cgroup.Budget{Enable: true, ServerMemoryLow: "1G", AgentsCPUMax: "400000 100000",
			AgentsMemoryHigh: "13G", AgentsMemoryMax: "14G", AgentsMemorySwapMax: "16G"},
		FS: fs, Self: selfFile, PID: os.Getpid(), Logf: l.logf,
		Probe: func(string) error { return nil },
	}, l
}

const unit = "system.slice/fyr.service"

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

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

type logs struct {
	mu    sync.Mutex
	lines []string
}

func (m kv) GetKV(k string) (string, error) { return m[k], nil }
func (m kv) SetKV(k, v string) error        { m[k] = v; return nil }

func (l *logs) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}
