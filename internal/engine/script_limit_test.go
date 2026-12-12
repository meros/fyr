package engine

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// #39: a script that starts a background child returns at its time limit,
// and the child does not outlive it.
func TestScriptActionLimitKillsBackgroundChild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	// The limit fires once the script has recorded its child, not after a
	// fixed wall time: on a loaded host a 300ms timer could stop the shell
	// before `echo $!` wrote the pid (V0.script-limit-child-flake). The script
	// writes the pid to a temporary name and renames it, so the file is
	// never seen half written.
	ctx := newLimitCtx()
	defer ctx.expire()
	limited := make(chan time.Time, 1)
	go func() {
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(pidFile); err == nil && len(b) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		limited <- time.Now()
		ctx.expire()
	}()
	out, exit, err := runScriptLive(ctx, dir, []string{"sh", "-c", "sleep 600 & echo $! > child.pid.tmp && mv child.pid.tmp child.pid; wait"}, nil)
	took := time.Since(<-limited)
	if err == nil {
		t.Fatalf("a script past its limit reported success: %q", out)
	}
	if exit == 0 {
		t.Errorf("exit = 0 after the limit")
	}
	if !strings.Contains(out, "stopped after the time limit") {
		t.Errorf("output does not say the limit stopped it: %q", out)
	}
	if took > 3*time.Second {
		t.Errorf("runScript returned %s after its limit, want at once", took)
	}
	b, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("the script did not record its child: %v", rerr)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 {
		t.Fatalf("bad child pid %q", b)
	}
	if !gone(pid, 2*time.Second) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("the background child %d is still running after the script returned", pid)
	}
}

// limitCtx is a context whose deadline the test sets off by hand: Err
// reports DeadlineExceeded, as a time limit's context would, once expire
// is called.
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

// gone reports whether pid stops existing (or is only a zombie) within d.
func gone(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
		if st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
			// The state follows the ")" that ends the command name.
			if i := strings.LastIndexByte(string(st), ')'); i >= 0 && strings.HasPrefix(string(st[i+1:]), " Z") {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}
