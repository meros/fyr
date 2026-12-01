package approval

import (
	"strings"
	"testing"
)

func TestParseApprovalJudge(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 25))
	cases := []struct {
		name   string
		in     string
		ok     bool
		allow  bool
		reason string
	}{
		{"allow", `{"decision":"allow","reason":"Routine build and test command"}`, true, true, "Routine build and test command"},
		{"ask", `{"decision":"ask","reason":"Modifies files outside the project"}`, true, false, "Modifies files outside the project"},
		{"fenced", "```json\n{\"decision\": \"ALLOW\", \"reason\": \"  pushing feature branch  \"}\n```", true, true, "pushing feature branch"},
		{"long reason", `{"decision":"ask","reason":"` + long + `"}`, true, false, strings.TrimSpace(strings.Repeat("word ", 18)) + "…"},
		{"deny fails closed", `{"decision":"deny","reason":"dangerous"}`, false, false, ""},
		{"unknown fails closed", `{"decision":"maybe","reason":"unsure"}`, false, false, ""},
		{"malformed fails closed", `not json at all`, false, false, ""},
		{"empty fails closed", ``, false, false, ""},
	}
	for _, c := range cases {
		allow, reason, ok := ParseJudge(c.in)
		if ok != c.ok || allow != c.allow || reason != c.reason {
			t.Errorf("%s: got (%v, %q, %v) want (%v, %q, %v)", c.name, allow, reason, ok, c.allow, c.reason, c.ok)
		}
	}
}

func TestFormatApprovalPrompt(t *testing.T) {
	prompt := FormatPrompt(PromptInput{
		ProjectName:   "acme",
		ProjectFolder: "/src/acme",
		ThreadTitle:   "Add feature",
		ThreadBranch:  "feat/x",
		Tool:          "Bash",
		Input:         map[string]any{"command": "go test ./...", "BypassSandbox": true},
		Subagent:      true,
		Messages: []Message{
			{Text: "Run tests and open a PR", FromParent: true},
			{Text: "Go ahead and push"},
		},
	})
	for _, want := range []string{
		"Project: acme",
		"Project folder: /src/acme",
		"Thread: Add feature",
		"Branch: feat/x",
		"Caller: subagent",
		"- [from parent thread] Run tests and open a PR",
		"- Go ahead and push",
		"<tool_call>",
		"</tool_call>",
		"go test ./...",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}

	// Huge tool input is truncated with an explicit marker.
	huge := FormatPrompt(PromptInput{
		ProjectName: "acme",
		Tool:        "Bash",
		Input:       map[string]any{"command": strings.Repeat("a", 20000)},
	})
	if !strings.Contains(huge, "...[truncated]") {
		t.Fatalf("expected truncated marker in huge prompt")
	}
}

func TestCanonicalApprovalKeyAndSummary(t *testing.T) {
	k1 := CanonicalKey("Bash", map[string]any{"a": 1, "b": "two"})
	k2 := CanonicalKey("Bash", map[string]any{"b": "two", "a": 1})
	k3 := CanonicalKey("Bash", map[string]any{"a": 2, "b": "two"})
	if k1 == "" || k1 != k2 {
		t.Fatalf("canonical keys should match: %q vs %q", k1, k2)
	}
	if k1 == k3 {
		t.Fatalf("different inputs should differ")
	}
	if got := ToolSummary("Bash", map[string]any{"command": "echo hi\necho bye"}); got != "echo hi …" {
		t.Fatalf("summary: %q", got)
	}
}
