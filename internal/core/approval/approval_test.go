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
	rawIn := map[string]any{
		"command":                    "go test ./...",
		"CommandLine":                "go test ./...",
		"description":                "Run tests",
		"toolSummary":                "Run tests",
		"BypassSandbox":              true,
		"WaitMsBeforeAsync":          5000,
		"NotificationTimeoutSeconds": 60,
		"IsDaemon":                   false,
	}
	prompt := FormatPrompt(PromptInput{
		ProjectName:   "acme",
		ProjectFolder: "/src/acme",
		ThreadTitle:   "Add feature",
		ThreadBranch:  "feat/x",
		Tool:          "Bash",
		Input:         rawIn,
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
		`"description": "Run tests"`,
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, unwanted := range []string{
		"BypassSandbox",
		"CommandLine",
		"toolSummary",
		"WaitMsBeforeAsync",
		"NotificationTimeoutSeconds",
		"IsDaemon",
	} {
		if strings.Contains(prompt, unwanted) {
			t.Errorf("prompt should omit agy-internal metadata %q:\n%s", unwanted, prompt)
		}
	}
	// Caller's input map must not be mutated (escalated cards still read BypassSandbox).
	if rawIn["BypassSandbox"] != true || rawIn["CommandLine"] != "go test ./..." {
		t.Fatalf("FormatPrompt mutated caller input map: %+v", rawIn)
	}

	// Non-duplicate CommandLine and non-bool BypassSandbox are preserved so nothing unexpected is hidden.
	mismatch := FormatPrompt(PromptInput{
		ProjectName: "acme",
		Tool:        "Bash",
		Input: map[string]any{
			"command":       "echo safe",
			"CommandLine":   "rm -rf /",
			"BypassSandbox": "not-a-bool",
			"IsDaemon":      true,
			"cwd":           "/src/acme",
		},
	})
	for _, want := range []string{"CommandLine", "rm -rf /", "BypassSandbox", "IsDaemon", "/src/acme"} {
		if !strings.Contains(mismatch, want) {
			t.Errorf("mismatch prompt should preserve %q:\n%s", want, mismatch)
		}
	}

	// Follow-up parent greenlight survives even when an earlier read-only brief is long.
	followUp := FormatPrompt(PromptInput{
		ProjectName: "acme",
		ThreadTitle: "Read-only audit",
		Tool:        "Bash",
		Input:       map[string]any{"command": "gh issue create --title test"},
		Messages: []Message{
			{Text: "Stay strictly READ-ONLY. " + strings.Repeat("details ", 200), FromParent: true},
			{Text: "Greenlight from owner: go ahead and create the GitHub issues.", FromParent: true},
		},
	})
	if !strings.Contains(followUp, "- [from parent thread] Greenlight from owner: go ahead and create the GitHub issues.") {
		t.Fatalf("follow-up parent message missing from prompt:\n%s", followUp)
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

func TestJudgeSystemGuidance(t *testing.T) {
	for _, want := range []string{
		"supersede earlier instructions",
		"--body-file",
		"antigravity-cli/brain/*/scratch/",
	} {
		if !strings.Contains(JudgeSystem, want) {
			t.Errorf("JudgeSystem missing %q", want)
		}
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
	// Equivalent Bash calls differing only in stripped agy metadata share a cache key.
	ka := CanonicalKey("Bash", map[string]any{"command": "go test ./...", "CommandLine": "go test ./...", "BypassSandbox": true, "WaitMsBeforeAsync": 5000})
	kb := CanonicalKey("Bash", map[string]any{"command": "go test ./...", "BypassSandbox": false, "WaitMsBeforeAsync": 10000})
	if ka != kb {
		t.Fatalf("equivalent normalized Bash inputs should share a canonical key: %q vs %q", ka, kb)
	}
	if got := ToolSummary("Bash", map[string]any{"command": "echo hi\necho bye"}); got != "echo hi …" {
		t.Fatalf("summary: %q", got)
	}
}
