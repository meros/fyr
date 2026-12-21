package clikit

import (
	"slices"

	"github.com/meros/fyr/internal/cli"
)

// Gate is what ToolGate decided about one tool call before any owner.
type Gate int

const (
	// GateAllow: the call runs.
	GateAllow Gate = iota
	// GateDeny: the call does not run; the reason says why when there is one.
	GateDeny
	// GateAsk: the owner decides (Handlers.Permission).
	GateAsk
)

// ToolGate is the one order in which an adapter that answers tool calls
// itself (agy's permission requests, pi's extension) decides them, on the
// call as Fyr names it (the adapter rule, package cli):
//
//  1. Fyr's check before the call (Handlers.BeforeTool) for the tools in
//     Check: the merge gate, the sudo gate, heavy-job slots. A deny ends it.
//  2. Blocked: a tool the launch disallowed.
//  3. Allowed: Fyr's own tools (Launch.AllowedTools) run without asking.
//  4. The permission mode: when the CLI enforces it itself (ModeByCLI) it
//     asked only about what its mode wants approved, so the owner decides;
//     otherwise NeedsPermission reads Mode as claude does.
//  5. With no Permission handler nobody is asked and the call runs.
type ToolGate struct {
	Check     []string
	Blocked   func(tool string) bool
	Allowed   []string
	Mode      string
	ModeByCLI bool
}

// Decide runs steps 1 to 5 for one call. note is what BeforeTool wants the
// agent told with the call's result; reason is BeforeTool's deny.
func (g ToolGate) Decide(h cli.Handlers, c cli.ToolCheck) (d Gate, reason, note string) {
	if h.BeforeTool != nil && slices.Contains(g.Check, c.Tool) {
		v := h.BeforeTool(c)
		if v.Deny != "" {
			return GateDeny, v.Deny, ""
		}
		note = v.Note
	}
	if g.Blocked != nil && g.Blocked(c.Tool) {
		return GateDeny, "", note
	}
	if MatchesToolPattern(c.Tool, g.Allowed) {
		return GateAllow, "", note
	}
	if h.Permission == nil {
		return GateAllow, "", note
	}
	if g.ModeByCLI || NeedsPermission(g.Mode, c.Tool, g.Allowed) {
		return GateAsk, "", note
	}
	return GateAllow, "", note
}
