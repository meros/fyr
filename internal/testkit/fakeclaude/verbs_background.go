package fakeclaude

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The verbs that leave work running after their turn: background agents
// and commands, and the turns the CLI begins by itself when they end.

// agentBG: emit progress deterministically and hold
// completion on an optional gate file instead of wall-clock sleeps.
func (f *fake) agentBG(text string) {
	first, _, _ := strings.Cut(text, "\n")
	gate := strings.TrimSpace(strings.TrimPrefix(first, "agentbg"))
	f.write(msg{"type": "system", "subtype": "task_started", "task_id": "ag1", "description": "Design mobile", "task_type": "local_agent", "is_backgrounded": true})
	f.assistant(msg{"type": "text", "text": "agent launched"})
	f.result(false, "success", "turn 1")
	f.write(msg{"type": "system", "subtype": "task_progress", "task_id": "ag1", "description": "Running build", "usage": msg{"tool_uses": 3, "total_tokens": 1200}})
	if gate == "" {
		return
	}
	go func() {
		for {
			if _, err := os.Stat(gate); err == nil {
				f.write(msg{"type": "system", "subtype": "task_notification", "task_id": "ag1", "status": "completed", "summary": "Design delivered"})
				return
			}
			select {
			case <-f.eof:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
}

func (f *fake) agentWork() {
	f.bgAgent.Store(true)
	f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{msg{"task_id": "ag2", "task_type": "local_agent", "description": "Audit sources"}}})
	f.write(msg{"type": "system", "subtype": "task_started", "task_id": "ag2", "tool_use_id": "tu_ag2", "description": "Audit sources", "task_type": "local_agent", "is_backgrounded": true})
	f.assistant(msg{"type": "text", "text": "agent launched"})
	f.result(false, "success", "turn 1")
	go func() {
		for f.bgAgent.Load() && !f.closed.Load() {
			time.Sleep(50 * time.Millisecond)
			f.write(msg{"type": "assistant", "session_id": f.session, "parent_tool_use_id": "tu_ag2",
				"message": msg{"role": "assistant", "content": []any{msg{"type": "text", "text": "reading sources"}}}})
		}
	}()
}

func (f *fake) bg() {
	f.assistant(msg{"type": "text", "text": "started a background task"})
	f.result(false, "success", "turn 1")
	go func() {
		time.Sleep(150 * time.Millisecond)
		f.initBG()
		f.assistant(msg{"type": "text", "text": "background task done"})
		time.Sleep(150 * time.Millisecond)
		f.result(false, "success", "turn 2")
	}()
}

// awaitGate returns once the file gate exists, or its folder is gone: the
// test that would make it is over.
func awaitGate(gate string) {
	for {
		if _, err := os.Stat(gate); err == nil {
			return
		}
		if _, err := os.Stat(filepath.Dir(gate)); err != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *fake) bgWait(text string) {
	ms, gate := num(text, 300), ""
	if w := strings.Fields(text); len(w) > 1 && filepath.IsAbs(w[1]) {
		gate = w[1]
	}
	task := msg{"task_id": "bw1", "task_type": "local_bash", "description": "Wait for the build"}
	f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{task}})
	f.write(msg{"type": "system", "subtype": "task_started", "task_id": "bw1", "description": "Wait for the build", "task_type": "local_bash", "is_backgrounded": true})
	f.assistant(msg{"type": "text", "text": "waiting for the build"})
	// The task counts before the result: a reader that closes stdin on
	// the result must find the exit waiting for it.
	f.bgwg.Add(1)
	f.result(false, "success", "turn 1")
	go func() {
		defer f.bgwg.Done()
		if gate != "" {
			awaitGate(gate)
		} else {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		f.write(msg{"type": "system", "subtype": "task_notification", "task_id": "bw1", "status": "completed", "summary": "Background command \"Wait for the build\" completed"})
		f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{}})
		f.initBG()
		f.assistant(msg{"type": "tool_use", "id": "tu_bw", "name": "Bash", "input": msg{"command": "cat build.output"}})
		if f.closed.Load() {
			f.refuse("tu_bw")
			f.assistant(msg{"type": "text", "text": "I've stopped as you asked."})
			f.bgResult("stopped")
			return
		}
		if f.request("bw_gate", msg{"subtype": "hook_callback", "callback_id": "gate",
			"input": msg{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": msg{"command": "cat build.output"}}}) == nil {
			f.refuse("tu_bw") // stdin closed while the hook was asked
			f.assistant(msg{"type": "text", "text": "I've stopped as you asked."})
			f.bgResult("stopped")
			return
		}
		f.toolResult("tu_bw", "build ok")
		f.assistant(msg{"type": "text", "text": "background read ok"})
		f.bgResult("background read ok")
	}()
}

// bgStuck: a background command that never ends, as a wait whose
// condition can no longer turn true does. bgremote is a wait on a remote
// system; bgnix delegates compilation to nix-daemon
// in another cgroup.
func (f *fake) bgStuck(word string) {
	tool, desc, cmd := "Bash", "Wait for both experiments to finish", "until false; do sleep 15; done"
	switch word {
	case "bgmonitor":
		tool, desc = "Monitor", "CI on the PR"
	case "bgremote":
		desc, cmd = "Wait for the deploy", "kubectl -n acme rollout status deploy/web --timeout=3600s"
	case "bgnix":
		desc, cmd = "Build the fixed app with upstream's flake", "nix build .#default 2>&1 | tail -20"
	}
	f.assistant(msg{"type": "tool_use", "id": "tu_stuck", "name": tool, "input": msg{"command": cmd, "run_in_background": true}})
	f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{msg{"task_id": "bs1", "task_type": "local_bash", "description": desc}}})
	f.write(msg{"type": "system", "subtype": "task_started", "task_id": "bs1", "tool_use_id": "tu_stuck", "description": desc, "task_type": "local_bash", "is_backgrounded": true})
	f.assistant(msg{"type": "text", "text": "I continue when it ends"})
	f.result(false, "success", "turn 1")
}

// deafVerb is deaf N.
func (f *fake) deafVerb(text string) {
	ms := num(text, 3000)
	task := msg{"task_id": "bd1", "task_type": "local_bash", "description": "Run the proxy"}
	f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{task}})
	f.write(msg{"type": "system", "subtype": "task_started", "task_id": "bd1", "description": "Run the proxy", "task_type": "local_bash", "is_backgrounded": true})
	f.assistant(msg{"type": "text", "text": "proxy started"})
	f.result(false, "success", "turn 1")
	f.deaf.Store(true)
	go func() {
		time.Sleep(time.Duration(ms) * time.Millisecond)
		f.write(msg{"type": "system", "subtype": "task_notification", "task_id": "bd1", "status": "stopped", "summary": "Background command \"Run the proxy\" was stopped"})
		f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{}})
		f.initBG()
		f.assistant(msg{"type": "text", "text": "the proxy stopped"})
		f.bgResult("the proxy stopped")
		os.Exit(0)
	}()
}
