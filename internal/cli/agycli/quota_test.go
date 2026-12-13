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
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 300 &\necho $! > "+pidFile+"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := ReadUsage(ctx, bin, ""); !errors.Is(err, context.DeadlineExceeded) {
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
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return // gone
		}
		if f := strings.Fields(string(st)); len(f) > 2 && f[2] == "Z" {
			return // ended, not yet reaped
		}
	}
	syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("agy's child %d outlived the read's time limit", pid)
}
