package agycli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/meros/fyr/internal/launchenv"
)

// ReadUsage runs `agy -p /usage --output-format json` non-interactively
// (zero turns, zero quota spent) and returns its stdout JSON. Launcher and
// API-key variables are scrubbed so the account login is always queried.
func ReadUsage(ctx context.Context, binary, _ string) ([]byte, error) {
	if binary == "" {
		binary = "agy"
	}
	cmd := exec.CommandContext(ctx, binary, "-p", "/usage", "--output-format", "json")
	cmd.Dir = os.TempDir()
	cmd.Env = launchenv.AgentEnv(CredentialVars)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if out := bytes.TrimSpace(stdout.Bytes()); len(out) > 0 {
			return out, err
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return bytes.TrimSpace(stdout.Bytes()), nil
}
