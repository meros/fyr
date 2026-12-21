package agycli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/proc"
)

// ReadUsage runs `agy -p /usage --output-format json` non-interactively
// (zero turns, zero quota spent) and returns its stdout JSON. Launcher and
// API-key variables are scrubbed so the account login is always queried.
func ReadUsage(ctx context.Context, binary, _ string) ([]byte, error) {
	binary = cli.BinaryOf(binary, Adapter{})
	// proc.Command: its own process group, killed whole on timeout, as agy
	// starts the MCP servers of the user's config for every run; and placed
	// where ctx says (quota.Service.Place, V0.agy-quota-background).
	cmd := proc.Command(ctx, binary, "-p", "/usage", "--output-format", "json")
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
