package clikit

import (
	"slices"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

var ask = func(cli.PermissionRequest) cli.PermissionReply { return cli.PermissionReply{} }

// Fyr's permission mode, read as claude reads it, when the CLI has none of
// its own (pi).
func TestGateReadsTheModeWhenTheCLIHasNone(t *testing.T) {
	t.Parallel()
	for mode, want := range map[string][]string{
		"":                  nil,
		"auto":              nil,
		"bypassPermissions": nil,
		"acceptEdits":       {"Bash", "mcp__x__y"},
		"default":           {"Bash", "Edit", "Write", "mcp__x__y"},
	} {
		g := ToolGate{Mode: mode, Allowed: []string{"mcp__fyr__*"}}
		var got []string
		for _, tool := range []string{"Bash", "Read", "Edit", "Write", "Grep", "mcp__fyr__ask", "mcp__x__y"} {
			if d, _, _ := g.Decide(cli.Handlers{Permission: ask}, cli.ToolCheck{Tool: tool}); d == GateAsk {
				got = append(got, tool)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("mode %q asks for %v, want %v", mode, got, want)
		}
	}
}

// A CLI that enforces its own mode (agy) asks only about what its mode
// wants approved: the owner decides each, except Fyr's own tools.
func TestGateAsksForEveryRequestWhenTheCLIKeepsTheMode(t *testing.T) {
	t.Parallel()
	g := ToolGate{ModeByCLI: true, Mode: "auto", Allowed: []string{"mcp__fyr__*"}}
	h := cli.Handlers{Permission: ask}
	for tool, want := range map[string]Gate{"Read": GateAsk, "Bash": GateAsk, "mcp__fyr__ask": GateAllow} {
		if d, _, _ := g.Decide(h, cli.ToolCheck{Tool: tool}); d != want {
			t.Errorf("%s: %v, want %v", tool, d, want)
		}
	}
	if d, _, _ := g.Decide(cli.Handlers{}, cli.ToolCheck{Tool: "Bash"}); d != GateAllow {
		t.Errorf("no Permission handler: %v, want allow", d)
	}
}

// Fyr's check runs first, only for the tools in Check, and its deny wins
// over the allowlist; a blocked tool is denied before the allowlist.
func TestGateOrder(t *testing.T) {
	t.Parallel()
	var checked []string
	h := cli.Handlers{Permission: ask, BeforeTool: func(c cli.ToolCheck) cli.Verdict {
		checked = append(checked, c.Tool)
		if c.Tool == "Bash" {
			return cli.Verdict{Deny: "no sudo"}
		}
		return cli.Verdict{Note: "slot taken"}
	}}
	g := ToolGate{Check: []string{"Bash", "Edit"}, Allowed: []string{"Bash", "Edit", "Write"},
		Blocked: func(t string) bool { return t == "Write" }}
	if d, why, _ := g.Decide(h, cli.ToolCheck{Tool: "Bash"}); d != GateDeny || why != "no sudo" {
		t.Errorf("Bash: %v %q", d, why)
	}
	if d, _, note := g.Decide(h, cli.ToolCheck{Tool: "Edit"}); d != GateAllow || note != "slot taken" {
		t.Errorf("Edit: %v %q", d, note)
	}
	if d, _, _ := g.Decide(h, cli.ToolCheck{Tool: "Write"}); d != GateDeny {
		t.Errorf("Write: %v, want deny", d)
	}
	if !slices.Equal(checked, []string{"Bash", "Edit"}) {
		t.Errorf("checked %v", checked)
	}
}
