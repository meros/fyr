package fakeclaude

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/meros/fyr/internal/toolname"
)

// The verbs of one turn that end it themselves: a reply, a question, a
// permission, a hook, a failure.

// launch: V0.50: what the adapter launched with (the key only as set or not).
func (f *fake) launch() {
	tok := "unset"
	if os.Getenv("ANTHROPIC_AUTH_TOKEN") != "" {
		tok = "set-" + os.Getenv("ANTHROPIC_AUTH_TOKEN")[len(os.Getenv("ANTHROPIC_AUTH_TOKEN"))-2:]
	}
	line := fmt.Sprintf("launch: base=%s token=%s effort=%s model=%s", os.Getenv("ANTHROPIC_BASE_URL"), tok, f.arg("--effort"), f.model)
	f.assistant(msg{"type": "text", "text": line})
	f.result(false, "success", line)
}

func (f *fake) recall() {
	f.assistant(msg{"type": "text", "text": "recall: " + f.firstUser()})
	f.result(false, "success", "done")
}

func (f *fake) ask() {
	r := f.request("ask1", msg{"subtype": "can_use_tool", "tool_name": "AskUserQuestion", "tool_use_id": "tu_ask",
		"input": msg{"questions": []any{
			msg{"question": "Which colour?", "header": "Colour", "multiSelect": false,
				"options": []any{msg{"label": "Red", "description": "Warm"}, msg{"label": "Blue", "description": "Cold"}}},
		}}})
	if r == nil {
		f.result(true, "error_during_execution", "interrupted")
		return
	}
	in, _ := r["updatedInput"].(msg)
	ans, _ := in["answers"].(msg)
	f.assistant(msg{"type": "text", "text": fmt.Sprintf("You chose %v", ans["Which colour?"])})
	f.result(false, "success", "done")
}

func (f *fake) approve() {
	r := f.request("perm1", msg{"subtype": "can_use_tool", "tool_name": "Bash", "tool_use_id": "tu_b",
		"input": msg{"command": "rm -rf build"}})
	if r == nil {
		f.result(true, "error_during_execution", "interrupted")
		return
	}
	f.assistant(msg{"type": "text", "text": fmt.Sprintf("Permission: %v", r["behavior"])})
	f.result(false, "success", "done")
}

func (f *fake) fail() {
	f.assistant(msg{"type": "text", "text": "Trying"})
	f.result(true, "success", "API Error: 400 invalid_request_error") // a failure that does not pass by itself (V0.overload-retry)
}

func (f *fake) hang() {
	f.assistant(msg{"type": "tool_use", "id": "tu_h", "name": "Bash", "input": msg{"command": "sleep 600"}})
	select {
	case <-f.interrupt:
		f.result(true, "error_during_execution", "")
	case <-time.After(30 * time.Second):
		f.result(false, "success", "woke")
	}
}

func (f *fake) pr() {
	f.assistant(msg{"type": "tool_use", "id": "tu_pr", "name": "Bash", "input": msg{"command": "gh pr create --fill"}})
	f.toolResult("tu_pr", "https://github.com/acme/app/pull/42\n")
	f.assistant(msg{"type": "text", "text": "Opened the PR."})
	f.result(false, "success", "done")
}

func (f *fake) sub() {
	f.assistant(msg{"type": "tool_use", "id": "tu_task", "name": "Task", "input": msg{"description": "look", "prompt": "look"}})
	f.write(msg{"type": "assistant", "session_id": f.session, "parent_tool_use_id": "tu_task",
		"message": msg{"role": "assistant", "content": []any{msg{"type": "text", "text": "subagent text"}}}})
	f.toolResult("tu_task", "found it")
	f.assistant(msg{"type": "text", "text": "The subagent found it."})
	f.result(false, "success", "done")
}

// sayMerge: V0.settle-merge-fixes (1): "merge" written in text, no call.
func (f *fake) sayMerge() {
	f.assistant(msg{"type": "text", "text": "merge\n\nCI is green on the PR."})
	f.result(false, "success", "merge")
}

func (f *fake) merge(text string) {
	url := strings.TrimSpace(strings.TrimPrefix(text, "merge"))
	in := msg{"change": url, "ask": "merge", "args": msg{"method": "squash", "head": "abc1234def"}, "reason": "asked", "after": "verify follow-up"}
	f.assistant(msg{"type": "tool_use", "id": "tu_m", "name": toolname.Prefix + toolname.ChangeRequest, "input": in})
	out := f.callMCP(toolname.ChangeRequest, in)
	f.assistant(msg{"type": "text", "text": "tool said: " + out})
	f.result(false, "success", "requested")
}

func (f *fake) gate() {
	r := f.request("hook1", msg{"subtype": "hook_callback", "callback_id": "gate",
		"input": msg{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": msg{"command": "gh pr merge 1 --squash"}}})
	hso, _ := r["hookSpecificOutput"].(msg)
	f.assistant(msg{"type": "text", "text": fmt.Sprintf("hook: %v %v", hso["permissionDecision"], hso["permissionDecisionReason"])})
	f.result(false, "success", "done")
}

// heavy: V0.heavy-hold-in-call: one Bash call whose gate hook may be held;
// the reply says how it was answered.
func (f *fake) heavy() {
	f.assistant(msg{"type": "tool_use", "id": "tu_heavy", "name": "Bash", "input": msg{"command": "make test"}})
	r := f.request("hookh", msg{"subtype": "hook_callback", "callback_id": "gate", "tool_use_id": "tu_heavy",
		"input": msg{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": msg{"command": "make test"}}})
	if r == nil {
		f.result(true, "error_during_execution", "")
		return
	}
	hso, _ := r["hookSpecificOutput"].(msg)
	f.toolResult("tu_heavy", "ok")
	f.assistant(msg{"type": "text", "text": fmt.Sprintf("hook: %v|%v|%v|timeout=%v", hso["permissionDecision"], hso["permissionDecisionReason"], hso["additionalContext"], f.gateTimeout.Load())})
	f.result(false, "success", "done")
}

func (f *fake) mcpStatus() {
	f.assistant(msg{"type": "text", "text": "mcp: " + f.mcpAtStart})
	f.result(false, "success", "done")
}

// silent: a turn the CLI took (acknowledged) and never answers: no output,
// no result, no open tool (V0.silent-turn-watchdog).
func (f *fake) silent() {
	select {}
}

// repliedSilent: a turn that answered and then holds itself open, as agy
// does while a command Fyr never saw start runs (V0.agy-steer-reply-stored).
func (f *fake) repliedSilent() {
	f.assistant(msg{"type": "text", "text": "the gate still runs"})
	select {}
}

func (f *fake) refused() {
	f.assistant(msg{"type": "tool_use", "id": "tu_ref", "name": "Bash", "input": msg{"command": "cat build.output"}})
	f.refuse("tu_ref")
	f.assistant(msg{"type": "text", "text": "stopped"})
	f.result(false, "success", "stopped")
}

func (f *fake) view(text string) {
	h := strings.TrimSpace(strings.TrimPrefix(text, "view"))
	out := f.publishView(h, "tu_view")
	f.assistant(msg{"type": "text", "text": "view: " + out})
	f.result(false, "success", "done")
}

func (f *fake) crash() {
	fmt.Fprintln(os.Stderr, "boom")
	os.Exit(3)
}

func (f *fake) echo(text string) {
	f.assistant(msg{"type": "text", "text": "echo: " + text})
	f.result(false, "success", "echo: "+text)
}
