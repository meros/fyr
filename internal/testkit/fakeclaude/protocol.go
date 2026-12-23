package fakeclaude

import (
	"encoding/json"
	"fmt"
)

// The stream-json side of the fake: its writes, its control requests to
// Fyr, the CLI's message queue and the messages every verb writes.

func (f *fake) write(m msg) {
	b, _ := json.Marshal(m)
	f.wmu.Lock()
	f.out.Write(append(b, '\n'))
	f.wmu.Unlock()
}

func (f *fake) request(id string, req msg) msg {
	ch := make(chan msg, 1)
	f.pmu.Lock()
	f.pending[id] = ch
	f.pmu.Unlock()
	f.write(msg{"type": "control_request", "request_id": id, "request": req})
	select {
	case r := <-ch:
		return r
	case <-f.interrupt:
		f.write(msg{"type": "control_cancel_request", "request_id": id})
		return nil
	case <-f.eof:
		// Nobody can answer once stdin is closed: the CLI cancels the
		// request and refuses the call (V0.133).
		return nil
	}
}

func (f *fake) lifecycle(uuid, state string) {
	if uuid != "" {
		f.write(msg{"type": "command_lifecycle", "command_uuid": uuid, "state": state, "session_id": f.session})
	}
}

func (f *fake) enqueue(q queued) {
	f.qmu.Lock()
	f.queue = append(f.queue, q)
	f.lifecycle(q.uuid, "queued")
	f.qmu.Unlock()
	select {
	case f.qsig <- struct{}{}:
	default:
	}
}

// takeAll empties the queue, reporting each message as started.
func (f *fake) takeAll() []queued {
	f.qmu.Lock()
	defer f.qmu.Unlock()
	out := f.queue
	f.queue = nil
	for _, q := range out {
		f.lifecycle(q.uuid, "started")
	}
	return out
}

func (f *fake) takeOne() (queued, bool) {
	f.qmu.Lock()
	defer f.qmu.Unlock()
	if len(f.queue) == 0 {
		return queued{}, false
	}
	q := f.queue[0]
	f.queue = f.queue[1:]
	f.lifecycle(q.uuid, "started")
	return q, true
}

// queueHas reports whether a waiting message passes ok.
func (f *fake) queueHas(ok func(queued) bool) bool {
	f.qmu.Lock()
	defer f.qmu.Unlock()
	for _, q := range f.queue {
		if ok(q) {
			return true
		}
	}
	return false
}

func (f *fake) cancelQueued(uuid string) bool {
	f.qmu.Lock()
	defer f.qmu.Unlock()
	for i, q := range f.queue {
		if q.uuid == uuid {
			f.queue = append(f.queue[:i:i], f.queue[i+1:]...)
			f.lifecycle(uuid, "cancelled")
			return true
		}
	}
	return false
}

func (f *fake) assistant(content ...msg) {
	for _, c := range content {
		if c["type"] == "text" {
			t, _ := c["text"].(string)
			f.record("assistant", t)
		}
	}
	f.write(msg{"type": "assistant", "session_id": f.session, "parent_tool_use_id": nil,
		"message": msg{"role": "assistant", "content": content}})
}

// toolResult writes the user message that carries a tool's result.
func (f *fake) toolResult(id, content string) {
	f.write(msg{"type": "user", "session_id": f.session, "parent_tool_use_id": nil, "message": msg{"role": "user",
		"content": []any{msg{"type": "tool_result", "tool_use_id": id, "content": content}}}})
}

// initBG writes the system init of a turn the CLI begins by itself.
func (f *fake) initBG() {
	f.write(msg{"type": "system", "subtype": "init", "session_id": f.session, "model": f.model, "capabilities": capabilities()})
}

func (f *fake) result(isErr bool, subtype, text string) {
	if !isErr && f.stopHook {
		active := false
		for i := 0; i < 5; i++ {
			f.stops++
			r := f.request(fmt.Sprintf("stop%d", f.stops), msg{"subtype": "hook_callback", "callback_id": "view",
				"input": msg{"hook_event_name": "Stop", "stop_hook_active": active, "background_tasks": []any{}, "last_assistant_message": text}})
			if r == nil || r["decision"] != "block" {
				break
			}
			reason, _ := r["reason"].(string)
			f.write(msg{"type": "user", "isSynthetic": true, "session_id": f.session, "parent_tool_use_id": nil,
				"message": msg{"role": "user", "content": []any{msg{"type": "text", "text": "Stop hook feedback:\n" + reason}}}})
			f.write(msg{"type": "system", "subtype": "notification", "key": "stop-hook-error", "priority": "immediate", "text": "Stop hook error occurred"})
			f.publishView("after stop hook", fmt.Sprintf("tu_v%d", f.stops))
			f.assistant(msg{"type": "text", "text": "Updated the view."})
			text, active = "Updated the view.", true
		}
	}
	f.write(msg{"type": "result", "subtype": subtype, "is_error": isErr, "result": text,
		"session_id": f.session, "num_turns": 1, "duration_ms": 5, "total_cost_usd": 0.001})
}

// bgResult writes the result of a turn the CLI began by itself: no
// duration or cost, as the CLI writes it.
func (f *fake) bgResult(text string) {
	f.write(msg{"type": "result", "subtype": "success", "is_error": false, "result": text, "session_id": f.session})
}

// rejectText is what claude 2.1.322 writes for a tool call it cancels when
// its input stream is closed (V0.133).
const rejectText = "The user doesn't want to take this action right now. STOP what you are doing and wait for the user to tell you how to proceed."

func (f *fake) refuse(id string) {
	f.write(msg{"type": "user", "session_id": f.session, "parent_tool_use_id": nil, "message": msg{"role": "user",
		"content": []any{msg{"type": "tool_result", "tool_use_id": id, "content": rejectText, "is_error": true}}},
		"tool_result_meta": []any{msg{"id": id, "non_execution_kind": "cancelled"}}})
}

// postToolUse asks the PostToolUse hook, when one is registered, and
// returns its additionalContext.
func (f *fake) postToolUse(id string, input msg) string {
	if !f.postHook {
		return ""
	}
	r := f.request(id, msg{"subtype": "hook_callback", "callback_id": "viewnudge", "input": input})
	hso, _ := r["hookSpecificOutput"].(msg)
	ctx, _ := hso["additionalContext"].(string)
	return ctx
}
