// V0.agents-unit against systemd and the kernel, in the user manager (the
// module's polkit rule is for the system manager; the mechanics are the
// same): a thread's CLI starts in a delegated scope of its own with
// memory.oom.group=0 (V0.oom-group-job), fyrd makes cli/ and job/ inside it
// with memory.oom.group=1 on job/, a kernel OOM in job/ ends the job alone
// and fyrd hears it, and an oomd-style kill of the scope (cgroup.kill) ends
// the thread and leaves the test (fyrd) alone.
//
//	FYR_REAL_SCOPES=1 go test ./internal/cgroup -run TestRealAgentsUnit -v
package cgroup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRealAgentsUnit(t *testing.T) {
	t.Parallel()
	if os.Getenv("FYR_REAL_SCOPES") == "" {
		t.Skip("set FYR_REAL_SCOPES=1 on a systemd host with a user manager")
	}
	l := &logs{}
	tr := Setup(Options{Budget: Budget{Enable: true, AgentsSlice: "fyr-agents-realtest.slice"}, userBus: true, Logf: l.logf})
	if tr == nil || tr.Layout() != LayoutScope {
		t.Fatalf("no scope layout: %v", l.lines)
	}
	t.Logf("%v", l.lines)
	_, wrap := tr.Launch("t_real")
	defer tr.Release("t_real")
	// The CLI (sh), a process beside it (sleep) and a job that waits for
	// its go, then grows without bound (tail of a file with no newline).
	gofile := filepath.Join(t.TempDir(), "go")
	cmd := exec.Command(wrap[0], append(append([]string{}, wrap[1:]...), "sh", "-c",
		`sleep 300 & sh -c 'while [ ! -e "$0" ]; do sleep 0.05; done; exec tail /dev/zero' `+gofile+` & wait`)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	sd := filepath.Join(tr.AgentsDir(), "fyr-agent-t_real.scope")
	var in []int
	for deadline := time.Now().Add(10 * time.Second); len(in) < 3; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the scope %s holds %v", sd, in)
		}
		in = pids(filepath.Join(sd, "cgroup.procs"))
	}
	if tr.threadDir("t_real") != sd {
		t.Fatalf("thread dir %s", tr.threadDir("t_real"))
	}
	b, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "cgroup"))
	if !strings.Contains(string(b), "/fyr-agents-realtest.slice/fyr-agent-t_real.scope") {
		t.Fatalf("the CLI runs in %s", b)
	}
	if g := read(t, filepath.Join(sd, "memory.oom.group")); g != "0" {
		t.Fatalf("the scope's memory.oom.group %s, want 0 (OOMPolicy=continue)", g)
	}
	// fyrd's cli/ and job/ inside the scope: the delegation works.
	tr.splitDir("t_real", sd)
	job := filepath.Join(sd, jobDir)
	if err := os.Mkdir(job, 0o755); err != nil {
		t.Fatal(err)
	}
	g := &JobGroups{Tree: tr}
	var heard []OOMKill
	g.OOMKilled = func(k OOMKill) { heard = append(heard, k) }
	g.made(job)
	if v := read(t, filepath.Join(job, "memory.oom.group")); v != "1" {
		t.Fatalf("job/ memory.oom.group %s", v)
	}
	put(job, "memory.max", "64M")
	put(job, "memory.swap.max", "0")
	hog := 0
	for _, p := range pids(filepath.Join(sd, CLIDir, "cgroup.procs")) {
		if b, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(p), "cmdline")); strings.Contains(string(b), "while") {
			hog = p
		}
	}
	if hog == 0 {
		t.Fatal("no job process")
	}
	if err := os.WriteFile(filepath.Join(job, "cgroup.procs"), []byte(strconv.Itoa(hog)), 0o644); err != nil {
		t.Fatalf("move %d into job/: %v", hog, err)
	}
	g.Tick(nil) // the baseline
	os.WriteFile(gofile, nil, 0o644)
	// The kernel's OOM in job/ ends the job; the CLI and its sleep live on.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if n, _ := readKey(filepath.Join(job, "memory.events"), "oom_group_kill"); n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no group kill in job/: %s", read(t, filepath.Join(job, "memory.events")))
		}
	}
	if left := pids(filepath.Join(sd, CLIDir, "cgroup.procs")); len(left) != 2 {
		t.Fatalf("cli/ after the job's OOM holds %v", left)
	}
	select {
	case err := <-done:
		t.Fatalf("the CLI ended with its job: %v", err)
	default:
	}
	g.Tick(nil)
	if len(heard) != 1 || heard[0].Group != "job" || heard[0].By != "kernel" {
		t.Fatalf("fyrd heard %+v", heard)
	}
	// oomd's kill.
	if err := os.WriteFile(filepath.Join(sd, "cgroup.kill"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the thread was not killed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the thread still runs")
	}
	self, _ := os.ReadFile("/proc/self/cgroup")
	if strings.Contains(string(self), "fyr-agents-realtest.slice") {
		t.Fatalf("the test runs in the slice: %s", self)
	}
}
