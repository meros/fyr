package agent

import (
	"strings"
	"testing"
)

// V0.settle-request, V0.merge-post-intent, V0.delivered: the prompt steers an
// agent whose purpose is delivered, wherever it landed, to settle_request
// with a kind, keeps open-ended and paused work off it, and requires
// settle/then/after on merge asks.
func TestFyrPromptNamesSettleRequest(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"mcp__fyr__settle_request {why, kind, ref?}",
		"wherever the work landed",
		"open-ended or paused",
		"put settle: true on that call",
		`after: "`,
	} {
		if !strings.Contains(FyrPrompt, want) {
			t.Errorf("FyrPrompt lacks %q", want)
		}
	}
}
