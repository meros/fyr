package agycli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
