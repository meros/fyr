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

	// The shared gate (clikit.ToolGate): Fyr's Bash check (merge gate, sudo
	// gate, heavy-job slots), the disabled CLI timers (schedule), Fyr's own
	// MCP tools allowed, then Fyr's permission mode. agy runs in its default
	// mode (mapPermissionMode), so it asks here before every command and
	// edit. An ACP reply carries neither the deny reason nor the check's note.
	gate := clikit.ToolGate{
		Check:   []string{"Bash"},
		Blocked: func(string) bool { return isTimerBlocked(rawName, c.spec.DisallowedTools) },
		Allowed: c.spec.AllowedTools,
		Mode:    c.spec.PermissionMode,
	}
	switch d, _, _ := gate.Decide(c.h, cli.ToolCheck{Tool: mappedName, Input: mappedArgs, ToolUseID: callID}); d {
	case clikit.GateDeny:
		c.replyPermission(rawID, idKey, denyID)
		return
	case clikit.GateAllow:
		c.replyPermission(rawID, idKey, allowID)
		return
	}

	// Ask the owner through Fyr's Permission handler (blocks until answered).
	if c.h.Requested != nil {
		c.h.Requested(idKey) // before the exit can find it open and Cancel it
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
