package agent

import (
	"strings"
	"testing"
)

// V0.settle-request, V0.merge-post-intent: the prompt steers a finished agent
// (including standalone Q&A / research turns and cancelled/paused tasks) to
// settle_request, and requires settle/then/after on merge asks.
func TestFyrPromptNamesSettleRequest(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"mcp__fyr__settle_request {why}",
		"standalone Q&A",
		"cancels or pauses",
		"Settle group",
		`after: "`,
	} {
		if !strings.Contains(FyrPrompt, want) {
			t.Errorf("FyrPrompt lacks %q", want)
		}
	}
}
