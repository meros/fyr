package fakeclaude

import (
	"fmt"
	"strings"
	"time"
)

// The verbs that run a tool: its hooks, and the queued messages a tool
// boundary takes in.

// tool N runs a tool for N ms and asks the PostToolUse hook.
func (f *fake) tool(text string) {
	ms := num(text, 500)
	f.assistant(msg{"type": "tool_use", "id": "tu_t", "name": "Bash", "input": msg{"command": "sleep 1"}})
	time.Sleep(time.Duration(ms) * time.Millisecond)
	f.toolResult("tu_t", "slept")
	ctx := f.postToolUse("post1", msg{"hook_event_name": "PostToolUse", "session_id": f.session, "tool_name": "Bash", "tool_use_id": "tu_t"})
	f.assistant(msg{"type": "text", "text": "context: " + ctx})
	f.result(false, "success", "context: "+ctx)
}

func (f *fake) subtool() {
	f.assistant(msg{"type": "tool_use", "id": "tu_agent", "name": "Agent", "input": msg{"description": "look", "prompt": "look", "subagent_type": "general-purpose"}})
	f.write(msg{"type": "assistant", "session_id": f.session, "parent_tool_use_id": "tu_agent",
		"message": msg{"role": "assistant", "content": []any{msg{"type": "tool_use", "id": "tu_sub_read", "name": "Read", "input": msg{"file_path": "go.mod"}}}}})
	f.write(msg{"type": "user", "session_id": f.session, "parent_tool_use_id": "tu_agent", "message": msg{"role": "user",
		"content": []any{msg{"type": "tool_result", "tool_use_id": "tu_sub_read", "content": "module x"}}}})
	sub := f.postToolUse("post_sub", msg{"hook_event_name": "PostToolUse", "session_id": f.session, "agent_id": "a5c5b30d842d78842",
		"agent_type": "general-purpose", "tool_name": "Read", "tool_use_id": "tu_sub_read"})
	f.toolResult("tu_agent", "found it")
	top := f.postToolUse("post_top", msg{"hook_event_name": "PostToolUse", "session_id": f.session, "tool_name": "Agent", "tool_use_id": "tu_agent"})
	line := "sub: " + sub + " top: " + top
	f.assistant(msg{"type": "text", "text": line})
	f.result(false, "success", line)
}

// slow N runs a tool for N ms, then takes in every queued message (V0.33).
func (f *fake) slow(text string) []queued {
	ms := num(text, 500)
	f.assistant(msg{"type": "tool_use", "id": "tu_s", "name": "Bash", "input": msg{"command": "sleep 1"}})
	time.Sleep(time.Duration(ms) * time.Millisecond)
	f.toolResult("tu_s", "slept")
	took := f.takeAll()
	f.tookIn(took)
	return took
}

// long N runs a foreground Bash call that background_tasks can move
// (V0.background-on-message).
func (f *fake) long(text string) []queued {
	ms := num(text, 2000)
	end := time.Now().Add(time.Duration(ms) * time.Millisecond)
	move := make(chan struct{})
	f.fgmu.Lock()
	f.fgID, f.fgMove = "tu_long", move
	f.fgmu.Unlock()
	f.assistant(msg{"type": "tool_use", "id": "tu_long", "name": "Bash", "input": msg{"command": fmt.Sprintf("sleep %d", ms/1000)}})
	out := "slept"
	timer := time.After(time.Until(end))
	if len(strings.Fields(text)) > 2 && strings.Fields(text)[2] == "queued" {
		// The timer fires once a message waits too: the command's end
		// never comes before the test's message, however slow the host.
		at := end
		done := make(chan time.Time, 1)
		go func() {
			for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
				waiting := f.queueHas(func(queued) bool { return true })
				if waiting && !time.Now().Before(at) {
					break
				}
			}
			done <- time.Now()
		}()
		timer = done
	}
	select {
	case <-timer:
		f.fgmu.Lock()
		f.fgID = ""
		f.fgmu.Unlock()
	case <-move:
		out = "Command was manually backgrounded by user with ID: bl1. Output is being written to: /tmp/bl1.output"
		f.write(msg{"type": "system", "subtype": "task_started", "task_id": "bl1", "tool_use_id": "tu_long", "description": "sleep", "task_type": "local_bash", "is_backgrounded": false})
		f.write(msg{"type": "system", "subtype": "task_updated", "task_id": "bl1", "patch": msg{"is_backgrounded": true}})
		f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{msg{"task_id": "bl1", "task_type": "local_bash", "description": "sleep"}}})
		f.bgwg.Add(1)
		go func() {
			defer f.bgwg.Done()
			time.Sleep(time.Until(end))
			f.write(msg{"type": "system", "subtype": "task_notification", "task_id": "bl1", "tool_use_id": "tu_long", "status": "completed", "summary": "Background command \"sleep\" completed"})
			f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{}})
		}()
	}
	f.toolResult("tu_long", out)
	took := f.takeAll()
	f.tookIn(took)
	return took
}

// hold is like slow, but the tool runs until a message "release" waits in
// the queue, so a test orders its steps without timing. stall's tool is no
// command: a WebFetch that hangs (V0.no-progress).
func (f *fake) hold(word string) []queued {
	if word == "stall" {
		f.assistant(msg{"type": "tool_use", "id": "tu_h", "name": "WebFetch", "input": msg{"url": "https://example.com/"}})
	} else {
		f.assistant(msg{"type": "tool_use", "id": "tu_h", "name": "Bash", "input": msg{"command": "sleep 1"}})
	}
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if f.queueHas(func(q queued) bool { return q.text == "release" }) {
			break
		}
	}
	f.toolResult("tu_h", "slept")
	took := f.takeAll()
	f.tookIn(took)
	return took
}
