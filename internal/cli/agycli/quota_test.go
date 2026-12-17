package agycli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReadUsageRunsSlashUsageAndScrubsEnv(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "agy")
	script := `#!/bin/sh
echo "stderr noise should not corrupt stdout" >&2
if [ "$1" != "-p" ] || [ "$2" != "/usage" ] || [ "$3" != "--output-format" ] || [ "$4" != "json" ]; then
  echo "bad args: $*" >&2
  exit 2
fi
if [ -n "$GEMINI_API_KEY" ] || [ -n "$FYR_RUNNER" ]; then
  echo "leaked env" >&2
  exit 3
fi
printf '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[]}}}\n'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEMINI_API_KEY", "should-be-scrubbed")
	t.Setenv("FYR_RUNNER", "/tmp/runner.sock")

	out, err := ReadUsage(context.Background(), bin, "")
	if err != nil {
		t.Fatalf("ReadUsage failed: %v", err)
	}
	if !strings.Contains(string(out), `"status":"SUCCESS"`) {
		t.Fatalf("unexpected stdout: %s", out)
	}
}

func TestReadUsageReturnsStderrOnError(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "agy")
	script := `#!/bin/sh
echo "authentication required" >&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := ReadUsage(context.Background(), bin, "")
	if err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected stderr in error, got %v", err)
	}
}

// V0.agy-quota-background: when the read's time is up, what agy started (its
// MCP servers) goes with it, not only agy.
func TestReadUsageTimeoutEndsWhatAgyStarted(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	tmpFile := pidFile + ".tmp"
	bin := filepath.Join(dir, "agy")
	script := "#!/bin/sh\nsleep 300 &\necho $! > '" + tmpFile + "' && mv '" + tmpFile + "' '" + pidFile + "'\nwait\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// Expire the context only after the script has atomically recorded its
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
	_, err := ReadUsage(ctx, bin, "")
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
	if !processGone(pid, 5*time.Second) {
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

func processGone(pid int, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return true
		}
		if i := strings.LastIndexByte(string(st), ')'); i >= 0 && strings.HasPrefix(string(st[i+1:]), " Z") {
			return true
		}
	}
	return false
}
