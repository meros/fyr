package claudecli

import (
	"context"
	"strings"
	"time"

	"github.com/meros/fyr/internal/claude"
	"github.com/meros/fyr/internal/cli"
)

// Decision 0045 (2), V0.typed-events-callbacks: Fyr's typed callbacks on
// Claude Code's control protocol. A checkpoint is a hook with a callback id;
// the answer is the hook's JSON. Nothing outside this package names a hook.

// The callback ids Fyr registers.
const (
	hookBeforeTool   = "gate"
	hookAfterTool    = "viewnudge"
	hookStop         = "view"
	hookSubagentStop = "substop"
	hookCompacted    = "compact"
)

// HookConfig is the initialize request's hooks for cp, nil for none.
func HookConfig(cp cli.Checkpoints) claude.Msg {
	h := claude.Msg{}
	if len(cp.BeforeTool) > 0 {
		pre := claude.Msg{"matcher": strings.Join(cp.BeforeTool, "|"), "hookCallbackIds": []string{hookBeforeTool}}
		if cp.BeforeToolTimeout > 0 {
			pre["timeout"] = int(cp.BeforeToolTimeout / time.Second)
		}
		h["PreToolUse"] = []claude.Msg{pre}
	}
	if cp.SubagentStop {
		h["SubagentStop"] = []claude.Msg{{"hookCallbackIds": []string{hookSubagentStop}}}
	}
	if cp.Stop {
		h["Stop"] = []claude.Msg{{"hookCallbackIds": []string{hookStop}}}
	}
	if cp.AfterTool {
		h["PostToolUse"] = []claude.Msg{{"hookCallbackIds": []string{hookAfterTool}}}
	}
	if cp.Compacted {
		h["SessionStart"] = []claude.Msg{{"matcher": "compact", "hookCallbackIds": []string{hookCompacted}}}
	}
	if len(h) == 0 {
		return nil
	}
	return h
}

// wire sets the client's raw callbacks from h.
func wire(c *claude.Client, h cli.Handlers) {
	if h.Permission != nil {
		c.OnCanUseTool = func(req claude.Msg) claude.Msg { return Permission(h, req) }
	}
	c.OnCancel = h.Cancel
	c.OnHook = func(id string, in claude.Msg) claude.Msg { return Hook(h, id, in) }
}

// Permission answers a can_use_tool request with h.
func Permission(h cli.Handlers, req claude.Msg) claude.Msg {
	return permissionReply(h.Permission(permissionRequest(req)))
}

func permissionRequest(req claude.Msg) cli.PermissionRequest {
	r := cli.PermissionRequest{}
	r.ID, _ = req["request_id"].(string)
	r.Tool, _ = req["tool_name"].(string)
	r.Input, _ = req["input"].(map[string]any)
	r.ToolUseID, _ = req["tool_use_id"].(string)
	r.Agent, _ = req["agent_id"].(string)
	return r
}

func permissionReply(r cli.PermissionReply) claude.Msg {
	if r.Allow {
		return claude.Msg{"behavior": "allow", "updatedInput": orEmpty(r.Input)}
	}
	return claude.Msg{"behavior": "deny", "message": r.Message}
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Hook answers one hook callback with h; nil is no opinion.
func Hook(h cli.Handlers, id string, in claude.Msg) claude.Msg {
	str := func(k string) string { s, _ := in[k].(string); return s }
	agent := str("agent_id")
	switch id {
	case hookBeforeTool:
		if h.BeforeTool == nil {
			return nil
		}
		ti, _ := in["tool_input"].(map[string]any)
		v := h.BeforeTool(cli.ToolCheck{Tool: str("tool_name"), Input: ti, ToolUseID: str("tool_use_id"), Agent: agent, AgentType: str("agent_type")})
		if v.Deny != "" {
			return claude.Msg{"hookSpecificOutput": claude.Msg{"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": v.Deny}}
		}
		if v.Note != "" {
			return claude.Msg{"hookSpecificOutput": claude.Msg{"hookEventName": "PreToolUse", "additionalContext": v.Note}}
		}
	case hookAfterTool:
		if h.AfterTool == nil {
			return nil
		}
		if n := h.AfterTool(cli.ToolDone{ToolUseID: str("tool_use_id"), Agent: agent}); n != "" {
			return claude.Msg{"hookSpecificOutput": claude.Msg{"hookEventName": "PostToolUse", "additionalContext": n}}
		}
	case hookStop:
		if h.Stop == nil {
			return nil
		}
		bg, _ := in["background_tasks"].([]any)
		again, _ := in["stop_hook_active"].(bool)
		if r := h.Stop(cli.StopCheck{Agent: agent, Again: again, Background: len(bg), LastText: str("last_assistant_message")}); r != "" {
			return claude.Msg{"decision": "block", "reason": r}
		}
	case hookSubagentStop:
		if h.SubagentStop != nil {
			h.SubagentStop(agent)
		}
	case hookCompacted:
		if h.Compacted == nil {
			return nil
		}
		if n := h.Compacted(); n != "" {
			return claude.Msg{"hookSpecificOutput": claude.Msg{"hookEventName": "SessionStart", "additionalContext": n}}
		}
	}
	return nil
}

// Initialize registers cp's hooks and starts the session.
func (s session) Initialize(ctx context.Context, cp cli.Checkpoints) (cli.Msg, error) {
	return s.Client.Initialize(ctx, HookConfig(cp))
}
