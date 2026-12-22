package cgroup

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/slots"
)

// psRow is one line of `ps -A -o` TreePS: rss in KB, age and CPU in seconds.
func psRow(pid, ppid, rss, age int, cpu float64, args string) string {
	return fmt.Sprintf("%5d %5d %8d %02d:%02d %d:%05.2f S %s\n", pid, ppid, rss, age/60, age%60, int(cpu)/60, cpu-float64(int(cpu)/60*60), args)
}

func fixedPS(out *string) func() (string, error) {
	return func() (string, error) { return *out, nil }
}

type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) GetKV(key string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[key], nil
}

func (k *memKV) SetKV(key, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[key] = v
	return nil
}

func TestV207PsTableSkipsZombiesAndKeepsTheCommand(t *testing.T) {
	t.Parallel()
	now := boot.Add(time.Hour)
	out := " 10 1 2048 01-00:00:10 1:02.50 Ss claude --print\n 11 10 0 00:05 0:00.00 Z+ (sh)\n"
	tb := parseTreePS(out, now)
	r, ok := tb[10]
	if !ok || len(tb) != 1 {
		t.Fatalf("%+v", tb)
	}
	if r.RSS != 2048*1024 || r.cpu != 62.5 || r.Args != "claude --print" || !r.at.Equal(now.Add(-86410*time.Second)) {
		t.Fatalf("%+v", r)
	}
}

func TestV207ACPUCountGoesOnWhenAChildEnds(t *testing.T) {
	t.Parallel()
	out := psRow(10, 1, 1000, 600, 1, "claude") + psRow(20, 10, 4000, 60, 50, "cc a.c")
	r := &TreeReader{PS: fixedPS(&out)}
	clis := map[string]int{"t_a": 10}
	now := boot
	if rd := r.Read(now, clis); len(rd) != 1 || rd[0].CPU != nil || rd[0].Used != 0 || rd[0].Work != 5000*1024 {
		t.Fatalf("first read %+v", rd)
	}
	// The child gave 5 s more and ended; a new one used 5 s since the last read.
	out = psRow(10, 1, 1000, 610, 1, "claude") + psRow(21, 10, 2000, 5, 5, "cc b.c")
	now = now.Add(5 * time.Second)
	rd := r.Read(now, clis)
	if len(rd) != 1 || rd[0].CPU == nil || *rd[0].CPU != 1 || rd[0].Used != 5*time.Second {
		t.Fatalf("after a child ended %+v", rd)
	}
	// The CLI is away and back: the count goes on.
	out = psRow(30, 1, 1000, 1, 0, "other")
	now = now.Add(5 * time.Second)
	if rd := r.Read(now, clis); len(rd) != 0 {
		t.Fatalf("no CLI %+v", rd)
	}
	out = psRow(10, 1, 1000, 620, 2, "claude")
	now = now.Add(5 * time.Second)
	if rd := r.Read(now, clis); len(rd) != 1 || rd[0].Used < 6*time.Second {
		t.Fatalf("back %+v", rd)
	}
}

func TestV207AHoldThatMeasuredNothingTeachesNothing(t *testing.T) {
	t.Parallel()
	kv := &memKV{}
	kv.SetKV(learn.CostsKey, `{"fyr: make test":{"demand":0,"peak":0,"walls":[60],"runs":9},"fyr: yarn build":{"demand":2,"peak":5,"walls":[60],"runs":3}}`)
	j := &Jobs{KV: kv}
	if _, ok := j.Learned("fyr: make test"); ok {
		t.Fatal("a stored class without measures still counts")
	}
	if l, ok := j.Learned("fyr: yarn build"); !ok || l.Runs != 3 {
		t.Fatalf("%+v %v", l, ok)
	}
	p := slots.New(1)
	p.Acquire("t_a", resource.Test)
	t0 := time.Now()
	j.Tick(nil, nil, p.Snapshot(), nil, nil, t0)
	j.Tick(nil, nil, p.Snapshot(), nil, nil, t0.Add(time.Minute))
	p.Release("t_a")
	j.Tick(nil, nil, p.Snapshot(), nil, nil, t0.Add(2*time.Minute))
	if _, ok := j.Learned("test"); ok {
		t.Fatal("a hold without readings taught its class")
	}
	if len(j.Records()) != 1 {
		t.Fatalf("%+v", j.Records())
	}
}

type sentSignal struct {
	pid int
	sig syscall.Signal
}

func stopGroups(out *string, kv *memKV, sent *[]sentSignal) *ProcStops {
	return &ProcStops{Trees: &TreeReader{PS: fixedPS(out)}, KV: kv,
		CLIs: func() map[string]int { return map[string]int{"t_a": 10} },
		Kill: func(p int, s syscall.Signal) error { *sent = append(*sent, sentSignal{p, s}); return nil }}
}

func TestV207CAPauseStopsTheJobNeverTheCLIAndResumesIt(t *testing.T) {
	t.Parallel()
	out := psRow(10, 1, 1, 600, 1, "claude --print make test") + psRow(11, 10, 1, 500, 1, "node mcp.js") +
		psRow(20, 10, 1, 9, 1, `/bin/zsh -c eval 'cd web && make  test'`) + psRow(21, 20, 1, 8, 1, "go tool compile") +
		psRow(30, 1, 1, 9, 1, "make test")
	kv := &memKV{}
	var sent []sentSignal
	g := stopGroups(&out, kv, &sent)
	if g.Freeze("t_a") {
		t.Fatal("a pause without a known command")
	}
	g.Seen("t_a", "make test")
	if !g.Freeze("t_a") || !g.Frozen("t_a") {
		t.Fatal("not paused")
	}
	if fmt.Sprint(sent) != fmt.Sprint([]sentSignal{{20, syscall.SIGSTOP}, {21, syscall.SIGSTOP}}) {
		t.Fatalf("%v", sent)
	}
	if !strings.Contains(kv.m[stoppedKey], "20") {
		t.Fatalf("not stored: %q", kv.m[stoppedKey])
	}
	sent = nil
	g.Thaw("t_a")
	if g.Frozen("t_a") || len(sent) != 2 || sent[0].sig != syscall.SIGCONT || kv.m[stoppedKey] != "{}" {
		t.Fatalf("%v %q", sent, kv.m[stoppedKey])
	}
}

func TestV207CUndeclaredWorkStopsItsRootsAndEndsWhenTheyAreGone(t *testing.T) {
	t.Parallel()
	out := psRow(10, 1, 1, 600, 1, "claude") + psRow(20, 10, 1, 9, 1, "sh job.sh") + psRow(21, 20, 1, 8, 1, "node x.js") + psRow(40, 1, 1, 9, 1, "elsewhere")
	var sent []sentSignal
	g := stopGroups(&out, &memKV{}, &sent)
	if g.FreezeUndeclared("t_a", []Root{{PID: 40}}) {
		t.Fatal("a root outside the CLI's tree was stopped")
	}
	if !g.FreezeUndeclared("t_a", []Root{{PID: 20}}) || len(sent) != 2 || !g.Frozen("t_a") {
		t.Fatalf("%v", sent)
	}
	if g.UndeclaredEmpty("t_a") {
		t.Fatal("its processes live")
	}
	out = psRow(10, 1, 1, 600, 1, "claude")
	if !g.UndeclaredEmpty("t_a") {
		t.Fatal("its processes are gone")
	}
	sent = nil
	g.EndUndeclared("t_a")
	if g.Frozen("t_a") || len(sent) != 2 || sent[0].sig != syscall.SIGCONT {
		t.Fatalf("%v", sent)
	}
}

func procState(t *testing.T, pid int) string {
	t.Helper()
	b, _ := exec.Command("ps", "-o", "state=", "-p", fmt.Sprint(pid)).Output()
	return strings.TrimSpace(string(b))
}

func waitState(t *testing.T, pid int, want func(string) bool, what string) {
	t.Helper()
	s := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if s = procState(t, pid); want(s) {
			return
		}
	}
	t.Fatalf("pid %d is not %s: state %q", pid, what, s)
}

// Real processes: a stop holds them, and a new fyrd resumes what the last left.
func TestV207CAStopSurvivesARestartAndTheNextStartResumes(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("no ps")
	}
	cli := exec.Command("sh", "-c", "sh -c 'sleep 30; :' & wait")
	if err := cli.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { syscall.Kill(cli.Process.Pid, syscall.SIGKILL); cli.Wait() }()
	reader := &TreeReader{PS: func() (string, error) {
		b, err := exec.Command("ps", "-A", "-o", TreePS).Output()
		return string(b), err
	}}
	pid := cli.Process.Pid
	var job []int
	for end := time.Now().Add(5 * time.Second); len(job) < 2 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		tb, ok := reader.Table(time.Now())
		if !ok {
			t.Fatal("no process table")
		}
		job = Under(tb.Kids(), pid)[1:]
	}
	if len(job) < 2 {
		t.Fatalf("the job did not start: %v", job)
	}
	defer func() {
		for _, p := range job {
			syscall.Kill(p, syscall.SIGKILL)
		}
	}()
	kv := &memKV{}
	clis := func() map[string]int { return map[string]int{"t_a": pid} }
	g := &ProcStops{Trees: reader, CLIs: clis, KV: kv}
	if !g.FreezeUndeclared("t_a", []Root{{PID: job[0]}}) {
		t.Fatal("not stopped")
	}
	stopped := func(s string) bool { return strings.HasPrefix(s, "T") }
	for _, p := range job {
		waitState(t, p, stopped, "stopped")
	}
	if s := procState(t, pid); stopped(s) {
		t.Fatalf("the CLI stopped: %q", s)
	}
	next := &ProcStops{Trees: reader, CLIs: clis, KV: kv}
	next.ResumeStopped()
	for _, p := range job {
		waitState(t, p, func(s string) bool { return s != "" && !stopped(s) }, "running")
	}
	if kv.m[stoppedKey] != "{}" {
		t.Fatalf("%q", kv.m[stoppedKey])
	}
}

// Real processes: RotateUndeclared takes turns between two real child processes
// via SIGSTOP/SIGCONT without stopping the CLI, and KillJob ends both parts.
func TestProcStopsRealTurnsAndKill(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("no ps")
	}
	cli := exec.Command("sh", "-c", "sleep 30 & sleep 30 & wait")
	if err := cli.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { syscall.Kill(cli.Process.Pid, syscall.SIGKILL); cli.Wait() }()
	reader := &TreeReader{PS: func() (string, error) {
		b, err := exec.Command("ps", "-A", "-o", TreePS).Output()
		return string(b), err
	}}
	pid := cli.Process.Pid
	var kids []int
	for end := time.Now().Add(5 * time.Second); len(kids) < 2 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		tb, ok := reader.Table(time.Now())
		if !ok {
			t.Fatal("no process table")
		}
		kids = Under(tb.Kids(), pid)[1:]
	}
	if len(kids) < 2 {
		t.Fatalf("the two workers did not start: %v", kids)
	}
	defer func() {
		for _, p := range kids {
			syscall.Kill(p, syscall.SIGKILL)
		}
	}()
	a, b := kids[0], kids[1]
	kv := &memKV{}
	g := &ProcStops{Trees: reader, CLIs: func() map[string]int { return map[string]int{"t_a": pid} }, KV: kv}
	units := []Unit{{PID: a}, {PID: b}}
	stopped := func(s string) bool { return strings.HasPrefix(s, "T") }
	running := func(s string) bool { return s != "" && !stopped(s) && !strings.HasPrefix(s, "Z") }

	if !g.RotateUndeclared("t_a", units, a) {
		t.Fatal("first turn did not stop b")
	}
	waitState(t, b, stopped, "stopped")
	waitState(t, a, running, "running")
	if s := procState(t, pid); stopped(s) {
		t.Fatalf("the CLI stopped: %q", s)
	}
	if !g.RotateUndeclared("t_a", units, b) {
		t.Fatal("second turn did not stop a")
	}
	waitState(t, a, stopped, "stopped")
	waitState(t, b, running, "running")
	if n := g.KillJob("t_a", true); n < 2 {
		t.Fatalf("KillJob killed %d, want at least 2 (both parts)", n)
	}
	for _, p := range []int{a, b} {
		waitState(t, p, func(s string) bool { return s == "" || strings.HasPrefix(s, "Z") }, "exited")
	}
}
