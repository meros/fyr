package agycli

import (
	"fmt"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/clikit"
)

type acpPermKind string

const (
	permAllowOnce    acpPermKind = "allow_once"
	permAllowAlways  acpPermKind = "allow_always"
	permRejectOnce   acpPermKind = "reject_once"
	permRejectAlways acpPermKind = "reject_always"
)

func (c *acpSession) handleServerRequest(rawID any, idKey, method string, rawParams any) {
	if method != "session/request_permission" {
		_ = c.Write(cli.Msg{
			"jsonrpc": "2.0",
			"id":      rawID,
			"error":   cli.Msg{"code": -32601, "message": "unsupported method: " + method},
		})
		c.Answered(idKey)
		return
	}
	params, _ := rawParams.(map[string]any)
	if sid, _ := params["sessionId"].(string); sid != "" {
		c.mu.Lock()
		if c.sessionID == "" {
			c.sessionID = sid
		}
		c.mu.Unlock()
	}
	tc, _ := params["toolCall"].(map[string]any)
	rawName, _ := tc["name"].(string)
	if rawName == "" {
		rawName, _ = tc["title"].(string)
	}
	callID, _ := tc["toolCallId"].(string)
	args, _ := tc["args"].(map[string]any)
	if args == nil {
		args, _ = tc["rawInput"].(map[string]any)
	}
	c.mu.Lock()
	mcpNames := c.mcpNames
	c.mu.Unlock()
	mappedName, mappedArgs := translateToolCall(rawName, args, mcpNames)
	options, _ := params["options"].([]any)

	allowID, denyID := pickPermissionOptions(options)

	// 1. Fyr's check before the call (merge gate, sudo gate, heavy-job slots).
	if mappedName == "Bash" && c.h.BeforeTool != nil {
		if v := c.h.BeforeTool(cli.ToolCheck{Tool: mappedName, Input: mappedArgs, ToolUseID: callID}); v.Deny != "" {
			c.replyPermission(rawID, idKey, denyID)
			return
		}
	}

	// 2. Enforce disabled CLI timers (schedule) when Fyr's watch tool is active.
	if isTimerBlocked(rawName, c.spec.DisallowedTools) {
		c.replyPermission(rawID, idKey, denyID)
		return
	}

	// 3. Auto-allow Fyr's own MCP tools (e.g. mcp__fyr__*).
	if matchesToolPattern(mappedName, c.spec.AllowedTools) {
		c.replyPermission(rawID, idKey, allowID)
		return
	}

	// 4. Ask the owner through Fyr's Permission handler (blocks until answered).
	if c.h.Permission == nil {
		c.replyPermission(rawID, idKey, allowID)
		return
	}
	c.mu.Lock()
	if c.exited || clikit.IsClosed(c.readDone) {
		c.mu.Unlock()
		return
	}
	c.cancelSettleLocked()
	c.openPerms[idKey] = true
	c.mu.Unlock()
	ans := c.h.Permission(cli.PermissionRequest{ID: idKey, Tool: mappedName, Input: mappedArgs, ToolUseID: callID})
	c.mu.Lock()
	delete(c.openPerms, idKey)
	c.mu.Unlock()

	if ans.Allow {
		c.replyPermission(rawID, idKey, allowID)
	} else {
		c.replyPermission(rawID, idKey, denyID)
	}
}

func (c *acpSession) replyPermission(rawID any, idKey, optionID string) {
	var outcome cli.Msg
	if optionID != "" {
		outcome = cli.Msg{"outcome": "selected", "optionId": optionID}
	} else {
		outcome = cli.Msg{"outcome": "cancelled"}
	}
	if c.Write(cli.Msg{"jsonrpc": "2.0", "id": rawID, "result": cli.Msg{"outcome": outcome}}) == nil {
		c.Answered(idKey)
	}
}

func pickPermissionOptions(options []any) (allowID, denyID string) {
	for _, x := range options {
		m, _ := x.(map[string]any)
		if m == nil {
			continue
		}
		id, _ := m["optionId"].(string)
		kind := acpPermKind(fmt.Sprint(m["kind"]))
		switch kind {
		case permAllowOnce:
			if allowID == "" {
				allowID = id
			}
		case permAllowAlways:
			if allowID == "" {
				allowID = id
			}
		case permRejectOnce:
			if denyID == "" {
				denyID = id
			}
		case permRejectAlways:
			if denyID == "" {
				denyID = id
			}
		}
	}
	return allowID, denyID
}
