package agycli

import "github.com/meros/fyr/internal/cli"

// V0.usage-jobs (decision 0041). Proved against recorded protocol logs: the
// answer to session/prompt carries usage {inputTokens, outputTokens,
// cachedReadTokens, cachedWriteTokens, thoughtTokens, totalTokens} for that
// turn only (a later turn can be smaller than an earlier one), and
// totalTokens = input + cached read + output, so thinking is part of
// output, as with claude. The TurnEnded the adapter emits carries it. It
// names no model: the report's one model is "", which the meter gives the
// thread's.

// usage reads the usage of a session/prompt answer.
func usage(u map[string]any) (cli.UsageReport, bool) {
	if u == nil {
		return cli.UsageReport{}, false
	}
	c := cli.TokenCount{Input: cli.Num(u, "inputTokens"), Output: cli.Num(u, "outputTokens"),
		CacheRead: cli.Num(u, "cachedReadTokens"), CacheWrite5m: cli.Num(u, "cachedWriteTokens"), Thinking: cli.Num(u, "thoughtTokens")}
	if c.Zero() {
		return cli.UsageReport{}, false
	}
	return cli.UsageReport{Scope: cli.PerTurn, Models: map[string]cli.TokenCount{"": c}}, true
}
