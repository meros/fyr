// V0.agy-quota-background: an Antigravity quota read that runs out of time
// backs off instead of coming back a minute later, runs where Place says, and
// takes everything it started with it when its time is up.
package quota

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestAgySlowReadBacksOff(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	var slow atomic.Bool
	slow.Store(true)
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log, Profile{ID: "agy", Binary: "agy", Spec: &Spec{Kind: KindAgy}})
	s.ReadAgyUsage = func(context.Context, string, string) ([]byte, error) {
		hits.Add(1)
		if slow.Load() {
			return nil, context.DeadlineExceeded
		}
		return []byte(agyFixtureUsage), nil
	}
	get := func(want int32, step string) Status {
		t.Helper()
		st := s.Get(context.Background())[0]
		if n := hits.Load(); n != want {
			t.Fatalf("%s: %d reads, want %d", step, n, want)
		}
		return st
	}
	if st := get(1, "first"); !strings.Contains(st.Error, "in time") {
		t.Fatalf("first: %+v", st)
	}
	c.add(retryShort)
	get(1, "a minute after a slow read") // not another 20 s run a minute later
	c.add(TTL - retryShort)
	get(2, "after TTL")
	c.add(Backoff[0])
	get(2, "the second wait is longer")
	c.add(Backoff[1] - Backoff[0])
	get(3, "after the second wait")
	slow.Store(false)
	c.add(Backoff[2])
	if st := get(4, "answers again"); st.Error != "" || len(st.Windows) == 0 {
		t.Fatalf("after recovery: %+v", st)
	}
	c.add(TTL)
	get(5, "back on TTL") // a success resets the wait
	slow.Store(true)
	c.add(TTL)
	get(6, "slow again")
	c.add(TTL)
	get(7, "the wait starts over at TTL")
}

type placeKey struct{}

func TestAgyReadRunsWherePlaceSays(t *testing.T) {
	t.Parallel()
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log, Profile{ID: "agy", Binary: "agy", Spec: &Spec{Kind: KindAgy}})
	s.Place = func(ctx context.Context) context.Context { return context.WithValue(ctx, placeKey{}, "background") }
	var got atomic.Value
	s.ReadAgyUsage = func(ctx context.Context, _, _ string) ([]byte, error) {
		got.Store(ctx.Value(placeKey{}))
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the placed context lost its time limit")
		}
		return []byte(agyFixtureUsage), nil
	}
	if st := s.Get(context.Background())[0]; st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if got.Load() != "background" {
		t.Fatalf("the read ran in %v, not where Place said", got.Load())
	}
}

// fakeAgy is an agy that starts a child that would outlive it (as agy's MCP
// servers would) and never answers; the child's pid is written atomically to
// pidFile via a temp file and rename.
func fakeAgy(t *testing.T) (bin, pidFile string) {
	t.Helper()
	dir := t.TempDir()
	pidFile = filepath.Join(dir, "child.pid")
	tmpFile := pidFile + ".tmp"
	bin = filepath.Join(dir, "agy")
	script := "#!/bin/sh\nsleep 300 &\necho $! > '" + tmpFile + "' && mv '" + tmpFile + "' '" + pidFile + "'\nwait\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, pidFile
}

// gone waits until pid has ended (or is a zombie nobody reaped yet).
func gone(t *testing.T, pid int) bool {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return true
		}
		if i := strings.LastIndexByte(string(b), ')'); i >= 0 && strings.HasPrefix(string(b[i+1:]), " Z") {
			return true
		}
	}
	return false
}

func TestAgyReadTimeoutEndsWhatAgyStarted(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	bin, pidFile := fakeAgy(t)
	// Expire the context only after fakeAgy has atomically recorded its
	// child's pid, instead of racing a fixed wall-time timeout against /bin/sh
	// startup under load (V0.agycli-quota-test-flake).
	ctx := newLimitCtx()
	defer ctx.expire()
	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(pidFile); err == nil && len(strings.TrimSpace(string(b))) > 0 {
				ctx.expire()
				return
			}
			select {
			case <-stopWatch:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		ctx.expire()
	}()
	_, err := defaultReadAgyUsage(ctx, bin, "")
	close(stopWatch)
	<-watchDone
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v, want the deadline", err)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 {
		t.Fatalf("pid %q", b)
	}
	if !gone(t, pid) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("agy's child %d outlived the read's time limit", pid)
	}
}

// limitCtx is a context whose deadline the test triggers explicitly once the
// child is ready: Err reports DeadlineExceeded once expire is called.
type limitCtx struct {
	context.Context
	cancel context.CancelFunc
}

func newLimitCtx() limitCtx {
	ctx, cancel := context.WithCancel(context.Background())
	return limitCtx{ctx, cancel}
}

func (c limitCtx) expire() { c.cancel() }

func (c limitCtx) Err() error {
	if c.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}
