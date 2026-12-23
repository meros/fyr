package agent

import (
	"strings"
	"testing"
)

// a message typed on the View tab is an
// ordinary message, so the view prompt says nothing about one.
func TestViewPromptHasNoViewTabChat(t *testing.T) {
	t.Parallel()
	for _, old := range []string{"Typed on the live view tab", "View tab", "spoken"} {
		if strings.Contains(ViewPrompt, old) {
			t.Errorf("the view prompt still names %q", old)
		}
	}
}
