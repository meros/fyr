package clikit

import (
	"slices"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

var ask = func(cli.PermissionRequest) cli.PermissionReply { return cli.PermissionReply{} }

// Fyr's permission mode, read as claude reads it, for every CLI.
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

func TestGateWithoutAPermissionHandlerAllows(t *testing.T) {
	t.Parallel()
	if d, _, _ := (ToolGate{Mode: "default"}).Decide(cli.Handlers{}, cli.ToolCheck{Tool: "Bash"}); d != GateAllow {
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
