package agycli

import "github.com/meros/fyr/internal/tokens"

// V0.usage-jobs (decision 0041). Proved against recorded protocol logs: the
// answer to session/prompt carries usage {inputTokens, outputTokens,
// cachedReadTokens, cachedWriteTokens, thoughtTokens, totalTokens} for that
// turn only (a later turn can be smaller than an earlier one), and
// totalTokens = input + cached read + output, so thinking is part of
// output, as with claude. The TurnEnded the adapter emits carries it. It
// names no model: the report's one model is "", which the meter gives the
// thread's.

// usage reads the usage of a session/prompt answer.
func usage(u map[string]any) (tokens.Report, bool) {
	if u == nil {
		return tokens.Report{}, false
	}
	c := tokens.Count{Input: tokens.Num(u, "inputTokens"), Output: tokens.Num(u, "outputTokens"),
		CacheRead: tokens.Num(u, "cachedReadTokens"), CacheWrite5m: tokens.Num(u, "cachedWriteTokens"), Thinking: tokens.Num(u, "thoughtTokens")}
	if c.Zero() {
		return tokens.Report{}, false
	}
	return tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"": c}}, true
}
