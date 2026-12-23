package agycli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/clikit"
)

type acpToolStatus string

const (
	toolStatusPending    acpToolStatus = "pending"
	toolStatusInProgress acpToolStatus = "in_progress"
	toolStatusCompleted  acpToolStatus = "completed"
	toolStatusFailed     acpToolStatus = "failed"
	toolStatusCancelled  acpToolStatus = "cancelled"
)

type bgTool struct {
	id       string
	taskType string
	desc     string
}

func (c *acpSession) promoteOpenToolsLocked() (added []bgTool, all []cli.Task) {
	for id := range c.emittedTools {
		if c.finishedTools[id] {
			continue
		}
		if c.rawNames[id] == "invoke_subagent" {
			// V0.agy-subagents: invoke_subagent is a fast launch RPC tracked
			// through c.subagents once it completes.
			continue
		}
		if _, exists := c.bgTools[id]; exists {
			continue
		}
		bt, ok := c.toolDescs[id]
		if !ok {
			name := c.toolNames[id]
			if name == "" {
				name = c.rawNames[id]
			}
			taskType := "local_bash"
			if name == "Agent" || name == "Task" {
				taskType = "local_agent"
			}
			bt = bgTool{id: id, taskType: taskType, desc: name}
		}
		c.bgTools[id] = bt
		added = append(added, bt)
	}
	if len(added) == 0 {
		return nil, nil
	}
	sort.Slice(added, func(i, j int) bool { return added[i].id < added[j].id })
	all = c.allBackgroundTasksLocked()
	return added, all
}

func (c *acpSession) emitBackgroundChanged(all []cli.Task) {
	c.emit(0, cli.BackgroundTasks{Tasks: all})
}

func (c *acpSession) emitBackgroundStarted(added []bgTool, all []cli.Task) {
	c.emitBackgroundChanged(all)
	for _, bt := range added {
		c.emit(0, cli.TaskChanged{Phase: cli.TaskStarted, Task: cli.Task{ID: bt.id, ToolUseID: bt.id, Type: bt.taskType,
			Description: bt.desc, Background: true, ToolUses: -1, Tokens: -1}})
	}
}

func makeBGTool(callID, mappedName string, mappedArgs map[string]any) bgTool {
	taskType := "local_bash"
	if mappedName == "Agent" || mappedName == "Task" {
		taskType = "local_agent"
	}
	desc := ""
	for _, key := range []string{"description", "command", "prompt", "file_path", "pattern", "query"} {
		if v, ok := mappedArgs[key].(string); ok {
			if line := firstNonEmptyLine(v); line != "" {
				desc = line
				break
			}
		}
	}
	if desc == "" {
		desc = mappedName
	}
	return bgTool{id: callID, taskType: taskType, desc: desc}
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if r := []rune(line); len(r) > 120 {
				return string(r[:119]) + "…"
			}
			return line
		}
	}
	return ""
}

func (c *acpSession) handleNotification(method string, rawParams any, seq int64) bool {
	if method != "session/update" {
		return false
	}
	params, _ := rawParams.(map[string]any)
	if params == nil {
		return false
	}
	if sid, _ := params["sessionId"].(string); sid != "" {
		c.mu.Lock()
		if c.sessionID == "" {
			c.sessionID = sid
		}
		c.mu.Unlock()
	}
	upd, _ := params["update"].(map[string]any)
	if upd == nil {
		return false
	}
	kind, _ := upd["sessionUpdate"].(string)
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk", "tool_call":
		// V0.agy-prompt-steer: output after the end of a step is the next
		// step, which has read the steers the agent had.
		c.releaseAccepted()
	}
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk":
		// V0.agy-steer-read-idle: the model writes: it is in a step.
		c.mu.Lock()
		c.betweenSteps = false
		c.mu.Unlock()
	case "usage_update":
		// The step ended; the tool calls that follow run between steps.
		c.mu.Lock()
		c.betweenSteps = true
		c.mu.Unlock()
	}
	switch kind {
	case "agent_message_chunk":
		if content, _ := upd["content"].(map[string]any); content != nil {
			if t, _ := content["text"].(string); t != "" {
				wake := false
				c.mu.Lock()
				c.textBuf.WriteString(t)
				c.turnText.WriteString(t)
				if !c.turns.Prompted() {
					if c.turns.Owner() == clikit.Reattached {
						c.cancelSettleLocked()
					} else {
						c.turns.SelfStart()
						// Fallback settle window in case agy omits usage_update
						// (e.g. quota warnings); usage_update tightens this to settleDelay.
						// Not while a tool or subagent is open: the model wrote this
						// note and then waited on it, it did not end its turn.
						if len(c.openPerms) == 0 && !c.openToolLocked() && !c.hasRunningSubagentLocked() {
							c.armSettleLocked(3 * c.settleDelay)
							wake = true
						}
					}
				}
				c.mu.Unlock()
				if wake {
					c.signalWorker()
				}
			}
		}
		return false
	case "agent_thought_chunk":
		c.emitMu.Lock()
		c.mu.Lock()
		c.cancelSettleLocked()
		startUnsolicited := c.turns.SelfStart()
		c.mu.Unlock()
		if startUnsolicited {
			// V0.agy-reactive-wakeup: open the run immediately as "Thinking"
			// when a reactive wakeup starts thinking before its first tool call.
			c.emitAssistant(seq, cli.Thinking{})
			c.emitMu.Unlock()
			return true
		}
		c.emitMu.Unlock()
		return false
	case "usage_update":
		c.emitMu.Lock()
		wake := false
		flush := false
		c.mu.Lock()
		hasText := strings.TrimSpace(c.textBuf.String()) != ""
		owner := c.turns.Owner()
		if owner == clikit.SelfStarted &&
			hasText && len(c.openPerms) == 0 && !c.openToolLocked() && !c.hasRunningSubagentLocked() {
			c.armSettleLocked(c.settleDelay)
			wake = true
		} else if hasText && (owner == clikit.Reattached ||
			((owner == clikit.Prompted || owner == clikit.SelfStarted) && (c.hasRunningSubagentLocked() || c.openToolLocked()))) {
			// V0.agy-subagents, V0.agy-reattach-settle: agy holds session/prompt
			// open across interim status notes ("Waiting for tests/subagent...")
			// while commands or subagents run; flush the note right away without
			// closing the turn. A reattached prompted turn (clikit.Reattached) waits
			// for its JSON-RPC stopReason response rather than settling on silence.
			flush = true
		}
		if owner == clikit.Prompted && c.turns.Accepted() {
			// V0.agy-prompt-steer: the agent ends a step with usage_update and
			// reads a steer only after the step it was on. The reply so far
			// is that step's: it stands before the steer, not merged with the
			// reply that follows it.
			c.stepEnded = true
			flush = true
		}
		if owner == clikit.Prompted && hasText {
			// V0.agy-steer-reply-stored: a step's text is shown when the step
			// ends, not kept for the prompt's stopReason. agy holds a prompt
			// open while a command it started runs, one Fyr may not know of
			// (started before a fyrd restart adopted the process), and the
			// reply it wrote meanwhile was never stored.
			flush = true
		}
		c.mu.Unlock()
		if flush {
			c.flushAssistantText(0)
		}
		c.emitMu.Unlock()
		if wake {
			c.signalWorker()
		}
		return false
	case "plan":
		// V0.agent-plan: ACP's plan update is the agent's whole list of steps.
		c.emitMu.Lock()
		c.emit(0, acpPlan(upd))
		c.emitMu.Unlock()
		return false
	case "available_commands_update":
		if rawCmds, _ := upd["availableCommands"].([]any); len(rawCmds) > 0 {
			cmds := make([]cli.Msg, 0, len(rawCmds))
			evCmds := make([]cli.Command, 0, len(rawCmds))
			for _, x := range rawCmds {
				if m, ok := x.(map[string]any); ok {
					cmds = append(cmds, m)
					name, _ := m["name"].(string)
					desc, _ := m["description"].(string)
					hint, _ := m["argumentHint"].(string)
					if hint == "" {
						if inp, _ := m["input"].(map[string]any); inp != nil {
							hint, _ = inp["hint"].(string)
						}
					}
					evCmds = append(evCmds, cli.Command{Name: name, Description: desc, ArgumentHint: hint})
				}
			}
			// V0.agy-skills-discovery: agy sends available_commands_update
			// asynchronously after Initialize returns; emit a typed event so
			// Fyr updates the thread and folder command lists whenever it arrives.
			c.emitMu.Lock()
			c.mu.Lock()
			c.commands = cmds
			c.mu.Unlock()
			c.emit(seq, cli.Commands{Commands: evCmds})
			c.emitMu.Unlock()
			return true
		}
		return false
	case "config_option_update":
		c.mu.Lock()
		c.updateConfigOptionsLocked(upd["configOptions"])
		c.mu.Unlock()
		return false
	case "tool_call", "tool_call_update":
		return c.handleToolUpdate(upd, seq)
	}
	return false
}

func (c *acpSession) handleToolUpdate(upd map[string]any, seq int64) bool {
	callID, _ := upd["toolCallId"].(string)
	rawName, _ := upd["name"].(string)
	if callID == "" {
		return false
	}
	args, _ := upd["args"].(map[string]any)
	if args == nil {
		args, _ = upd["rawInput"].(map[string]any)
	}
	status := acpToolStatus(fmt.Sprint(upd["status"]))
	isTerminal := status == toolStatusCompleted || status == toolStatusFailed || status == toolStatusCancelled

	c.emitMu.Lock()
	defer c.emitMu.Unlock()

	c.mu.Lock()
	c.cancelSettleLocked()
	if rawName == "" {
		rawName = c.rawNames[callID]
	}
	if rawName == "" {
		rawName, _ = upd["title"].(string)
	}
	if rawName != "" {
		c.rawNames[callID] = rawName
	}
	if args != nil {
		switch rawName {
		case "invoke_subagent":
			c.subMeta[callID] = extractSubLaunchMeta(args)
		case "manage_subagents", "send_message":
			c.subToolArgs[callID] = copyMap(args)
		}
	}
	alreadyEmitted := c.emittedTools[callID]
	alreadyFinished := c.finishedTools[callID]
	mcpNames := c.mcpNames
	if !isTerminal {
		c.turns.SelfStart()
	}
	c.mu.Unlock()

	queued := false
	if !alreadyEmitted && rawName != "" {
		c.flushAssistantText(0)
		mappedName, mappedArgs := translateToolCall(rawName, args, mcpNames)
		bt := makeBGTool(callID, mappedName, mappedArgs)
		c.mu.Lock()
		c.emittedTools[callID] = true
		c.toolNames[callID] = mappedName
		c.toolDescs[callID] = bt
		c.mu.Unlock()
		c.emitAssistant(seq, cli.ToolCall{ID: callID, Name: mappedName, Input: mappedArgs})
		queued = true
	}

	if !alreadyFinished && isTerminal {
		if !queued {
			// Flush any interim assistant text written before this tool finished
			// (e.g. a background command completing right after a status note).
			c.flushAssistantText(0)
		}
		var wasBG bool
		var remainingBG []cli.Task
		var savedToolArgs map[string]any
		rearm := false
		c.mu.Lock()
		c.finishedTools[callID] = true
		if a, ok := c.subToolArgs[callID]; ok {
			savedToolArgs = a
			delete(c.subToolArgs, callID)
		}
		if _, ok := c.bgTools[callID]; ok {
			wasBG = true
			delete(c.bgTools, callID)
			remainingBG = c.allBackgroundTasksLocked()
		}
		// V0.agy-settle-final-text (amends V0.agy-open-tool-settle): a tool
		// ending is not a turn ending. The live streams complete a tool and
		// then think for seconds (sometimes minutes) before the next tool
		// batch or the final answer, so arming here closed a turn the model
		// was still answering — one continuous answer became dozens of runs.
		// Only an interrupted turn is armed here: its cancel already ended
		// the stream and the open tool is the last thing it waits on. A quiet
		// turn is settled by its last assistant text, which arms on arrival.
		if o := c.turns.Owner(); c.unsolicitedInterrupted && (o == clikit.NoTurn || o == clikit.SelfStarted) &&
			len(c.openPerms) == 0 && !c.openToolLocked() {
			c.armSettleLocked(c.settleDelay)
			rearm = true
		}
		c.mu.Unlock()
		resultText := extractToolResult(upd)
		resultSeq := seq
		if queued {
			resultSeq = 0 // already tracked seq on the tool_use message
		}
		c.emit(resultSeq, cli.Message{Role: cli.User, Blocks: []cli.Block{cli.ToolResult{ToolUseID: callID, Text: resultText,
			IsError: status == toolStatusFailed || status == toolStatusCancelled}}})
		if wasBG {
			taskStat := "completed"
			switch status {
			case toolStatusFailed:
				taskStat = "failed"
			case toolStatusCancelled:
				taskStat = "stopped"
			}
			c.emit(0, cli.TaskChanged{Phase: cli.TaskEnded, Task: cli.Task{ID: callID, Status: taskStat,
				Summary: firstNonEmptyLine(resultText), ToolUses: -1, Tokens: -1}})
			c.emitBackgroundChanged(remainingBG)
		}
		if status == toolStatusCompleted {
			callArgs := args
			if callArgs == nil {
				callArgs = savedToolArgs
			}
			switch rawName {
			case "invoke_subagent":
				c.startSubagent(callID, resultText)
			case "manage_subagents":
				c.handleManageSubagents(callArgs, resultText)
			case "send_message":
				c.handleSendMessage(callArgs)
			}
		} else if rawName == "invoke_subagent" {
			c.mu.Lock()
			delete(c.subMeta, callID)
			c.mu.Unlock()
		}
		if rearm {
			c.signalWorker()
		}
		queued = true
	}
	return queued
}

func extractToolResult(upd map[string]any) string {
	if rawContent, _ := upd["content"].([]any); len(rawContent) > 0 {
		var sb strings.Builder
		for _, x := range rawContent {
			m, _ := x.(map[string]any)
			if m == nil {
				continue
			}
			if inner, _ := m["content"].(map[string]any); inner != nil {
				if t, _ := inner["text"].(string); t != "" {
					if sb.Len() > 0 {
						sb.WriteByte('\n')
					}
					sb.WriteString(t)
					continue
				}
			}
			if t, _ := m["text"].(string); t != "" {
				if sb.Len() > 0 {
					sb.WriteByte('\n')
				}
				sb.WriteString(t)
			}
		}
		if sb.Len() > 0 {
			return unwrapToolResult(sb.String())
		}
	}
	if rawOut, _ := upd["rawOutput"].(map[string]any); rawOut != nil {
		if s, _ := rawOut["output"].(string); s != "" {
			return unwrapToolResult(s)
		}
		if b, err := json.Marshal(rawOut); err == nil {
			return unwrapToolResult(string(b))
		}
	}
	if s, _ := upd["rawOutput"].(string); s != "" {
		return unwrapToolResult(s)
	}
	return ""
}

// acpPlan reads an ACP plan update ({entries: [{content, priority, status}]})
// as Fyr's Plan (V0.agent-plan).
func acpPlan(upd map[string]any) cli.Plan {
	var p cli.Plan
	entries, _ := upd["entries"].([]any)
	for _, x := range entries {
		e, _ := x.(map[string]any)
		text, _ := e["content"].(string)
		if strings.TrimSpace(text) == "" {
			continue
		}
		st, _ := e["status"].(string)
		p.Steps = append(p.Steps, cli.PlanStep{Text: text, Status: cli.StepStatusOf(st)})
	}
	return p
}
