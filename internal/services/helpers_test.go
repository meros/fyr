package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
)

// The 19 Nov case: a process-compose stack and a compose client beside an e2e run in one thread.
func svcThread(t *testing.T) (*cgroup.Tree, string, string) {
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := cgroup.Setup(o)
	td := threadOf(tr, "t_a")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "stat"), fmt.Sprintf("cpu 1 2 3\nbtime %d\n", boot.Unix()))
	tick := func(s float64) int { return int(s * 100) }
	snap := "/home/u/.claude/shell-snapshots/snapshot-zsh-1.sh"
	fakeProc2(t, proc, 10, 1, tick(100), 100, "claude", "--output-format", "stream-json")
	fakeProc2(t, proc, 20, 10, tick(1000), 10, "/bin/zsh", "-c", "source "+snap+" && eval 'process-compose --config process-compose.yaml --tui=false'")
	fakeProc2(t, proc, 21, 20, tick(1001), 1000, "process-compose", "--config", "process-compose.yaml", "--tui=false")
	fakeProc2(t, proc, 22, 21, tick(1002), 900000, "postgres") // about 3.4 GB
	fakeProc2(t, proc, 30, 10, tick(1100), 10, "/bin/zsh", "-c", "source "+snap+" && eval 'docker compose -f devdocker/docker-compose.yaml --project-name acme-dev up'")
	fakeProc2(t, proc, 31, 30, tick(1101), 5000, "docker", "compose", "-f", "devdocker/docker-compose.yaml", "--project-name", "acme-dev", "up")
	fakeProc2(t, proc, 40, 10, tick(7200), 10, "/bin/zsh", "-c", "source "+snap+" && eval 'yarn e2e'")
	fakeProc2(t, proc, 41, 40, tick(7201), 500000, "node", "e2e.js")
	write(t, filepath.Join(td, "cgroup.procs"), "10\n20\n21\n22\n30\n31\n40\n41\n")
	return tr, td, proc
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

var boot = time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)

type svcKV map[string]string

func (m svcKV) GetKV(k string) (string, error) { return m[k], nil }

func (m svcKV) SetKV(k, v string) error { m[k] = v; return nil }

type kv map[string]string

func (m kv) GetKV(k string) (string, error) { return m[k], nil }

func (m kv) SetKV(k, v string) error { m[k] = v; return nil }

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

// threadOf is a thread's own cgroup: the parent of the cli/ leaf Thread
// returns (V0.job-limits).
func threadOf(tr *cgroup.Tree, id string) string {
	d := tr.Thread(id)
	if d == "" {
		return ""
	}
	return filepath.Dir(d)
}

// fakeProc2 is one process of a fake /proc with its start time (clock ticks after boot, 100 per second) and its
// resident pages.
func fakeProc2(t *testing.T, proc string, pid, ppid int, start int, rssPages int, argv ...string) {
	t.Helper()
	write(t, filepath.Join(proc, fmt.Sprint(pid), "cmdline"), strings.Join(argv, "\x00")+"\x00")
	// pid (comm) state ppid pgrp session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime
	// priority nice threads itrealvalue starttime
	write(t, filepath.Join(proc, fmt.Sprint(pid), "stat"), fmt.Sprintf("%d (x) S %d 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0 %d 0 0\n", pid, ppid, start))
	write(t, filepath.Join(proc, fmt.Sprint(pid), "statm"), fmt.Sprintf("100 %d 0 0 0 0 0\n", rssPages))
}

type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}

func (l *logs) has(prefix string) bool {
	for _, x := range l.lines {
		if strings.HasPrefix(x, prefix) {
			return true
		}
	}
	return false
}
