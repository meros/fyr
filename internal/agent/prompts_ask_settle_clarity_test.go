package agent

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/engine/tools"
)

// V0.ask-settle-clarity: an ask states what is live or tried and shows a
// visual choice's alternatives; work left to another thread or person does
// not keep this thread open, while the agent's own waits still do.
func TestAskAndSettleGuidanceClarity(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"prompt ask":    {FyrPrompt, []string{"what is already live or tried", "for a visual or layout choice, mcp__fyr__show the alternatives first"}},
		"prompt settle": {FyrPrompt, []string{"work left to another thread or person does not count: name who has it in one line", "no PR still needs you"}},
		"ask tool":      {tools.AskDesc, []string{"what is already live or tried", "show the alternatives with show before the card"}},
		"settle tool":   {tools.SettleRequestDesc, []string{"Work left to another thread or person does not keep the thread open", "no run_request or merge waiting"}},
	} {
		for _, w := range c.want {
			if !strings.Contains(c.text, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
}
