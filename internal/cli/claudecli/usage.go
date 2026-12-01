package claudecli

import (
	"bytes"
	"context"
	"fmt"
	"github.com/meros/fyr/internal/tokens"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/claudecli/streamjson"
	"github.com/meros/fyr/internal/proc"
)

// V0.usage-ledger (decision 0041). Proved against recorded protocol logs:
// result.modelUsage counts every model of the session (the main agent, its
// subagents and the CLI's own small-model calls) and keeps counting across a
// process that resumes the session; result.usage is the main agent's
// requests of this turn only.

// usage reads a result's usage. A result without modelUsage (an older CLI)
// reports nothing.
func usage(m cli.Msg) (tokens.Report, bool) {
	mu, _ := m["modelUsage"].(map[string]any)
	if len(mu) == 0 {
		return tokens.Report{}, false
	}
	r := tokens.Report{Scope: tokens.Cumulative, Models: map[string]tokens.Count{}}
	r.ID, _ = m["uuid"].(string)
	r.Session, _ = m["session_id"].(string)
	for model, x := range mu {
		v, _ := x.(map[string]any)
		if v == nil {
			continue
		}
		c := tokens.Count{Input: tokens.Num(v, "inputTokens"), Output: tokens.Num(v, "outputTokens"),
			CacheRead: tokens.Num(v, "cacheReadInputTokens"), Thinking: tokens.Num(v, "thinkingTokens"),
			WebSearch: tokens.Num(v, "webSearchRequests")}
		c.CacheWrite5m, c.CacheWrite1h = tokens.Num(v, "cacheCreationEphemeral5mInputTokens"), tokens.Num(v, "cacheCreationEphemeral1hInputTokens")
		if all := tokens.Num(v, "cacheCreationInputTokens"); c.CacheWrite5m+c.CacheWrite1h < all {
			c.CacheWrite5m += all - c.CacheWrite5m - c.CacheWrite1h // an older CLI: no split, the API's default TTL
		}
		r.Models[model] = c
	}
	if u, _ := m["usage"].(map[string]any); u != nil {
		c := APIUsage(u)
		r.Main = &c
	}
	return r, true
}

// ProbeArgs are a calibration run's flags (V0.usage-overhead): a print run
// with the CLI's own tools and system prompt, no settings files and no MCP
// server but the launch's, plus what Fyr adds to a thread (the appended
// prompt, its MCP config and allowed tools, the CLI tools it takes away).
func ProbeArgs(l cli.Launch) []string {
	args := []string{"-p", "--output-format", "json", "--no-session-persistence", "--setting-sources", "", "--strict-mcp-config"}
	if l.Model != "" {
		args = append(args, "--model", l.Model)
	}
	if l.MCPConfigFile != "" {
		args = append(args, "--mcp-config", l.MCPConfigFile)
	}
	if len(l.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(l.AllowedTools, ","))
	}
	if len(l.DisallowedTools) > 0 {
		args = append(args, "--disallowedTools", strings.Join(l.DisallowedTools, ","))
	}
	if l.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", l.SystemPrompt)
	}
	return args
}

var _ cli.Prober = Adapter{}

// Probe runs ProbeArgs once with prompt on stdin and returns the result.
func (a Adapter) Probe(ctx context.Context, l cli.Launch, prompt string) (cli.TurnEnded, error) {
	env, err := a.Env(l)
	if err != nil {
		return cli.TurnEnded{}, err
	}
	bin := l.Binary
	if bin == "" {
		bin = "claude"
	}
	cmd := proc.Command(ctx, bin, ProbeArgs(l)...)
	cmd.Dir = l.Dir
	cmd.Env = streamjson.Env(env...)
	cmd.Stdin = strings.NewReader(prompt)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	res, ok := printResult(out.Bytes())
	if !ok {
		msg := strings.TrimSpace(errb.String())
		if runErr != nil {
			return cli.TurnEnded{}, fmt.Errorf("claude: %s", cli.ErrText(msg, runErr.Error()))
		}
		return cli.TurnEnded{}, fmt.Errorf("claude: the probe printed no result")
	}
	return resultEvent(res), nil
}
