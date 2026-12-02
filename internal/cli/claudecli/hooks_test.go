package claudecli

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

// V0.typed-events-callbacks: checkpoints become the hooks Fyr always
// registered, and typed replies the JSON Claude Code reads.
func TestHookConfig(t *testing.T) {
	if HookConfig(cli.Checkpoints{}) != nil {
		t.Fatal("no checkpoints, no hooks")
	}
	got := js(HookConfig(cli.Checkpoints{BeforeTool: []string{"Bash"}, BeforeToolTimeout: 660 * time.Second, SubagentStop: true, Stop: true, AfterTool: true, Compacted: true}))
	want := `{"PostToolUse":[{"hookCallbackIds":["viewnudge"]}],"PreToolUse":[{"hookCallbackIds":["gate"],"matcher":"Bash","timeout":660}],` +
		`"SessionStart":[{"hookCallbackIds":["compact"],"matcher":"compact"}],"Stop":[{"hookCallbackIds":["view"]}],"SubagentStop":[{"hookCallbackIds":["substop"]}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestHookAnswers(t *testing.T) {
	var check cli.ToolCheck
	var stop cli.StopCheck
	var done cli.ToolDone
	var stopped string
	h := cli.Handlers{
		BeforeTool: func(c cli.ToolCheck) cli.Verdict {
			check = c
			if c.Input["command"] == "gh pr merge 1" {
				return cli.Verdict{Deny: "Fyr owns merges"}
			}
			return cli.Verdict{Note: "a nudge"}
		},
		AfterTool:    func(d cli.ToolDone) string { done = d; return "notices" },
		Stop:         func(c cli.StopCheck) string { stop = c; return "update the view" },
		SubagentStop: func(a string) { stopped = a },
		Compacted:    func() string { return "c_1 open" },
	}
	in := cli.Msg{"tool_name": "Bash", "tool_input": map[string]any{"command": "gh pr merge 1"}, "tool_use_id": "tu1", "agent_id": "ag", "agent_type": "Explore"}
	if got := js(Hook(h, "gate", in)); got != `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Fyr owns merges"}}` {
		t.Fatalf("deny %s", got)
	}
	if check.Tool != "Bash" || check.ToolUseID != "tu1" || check.Agent != "ag" || check.AgentType != "Explore" {
		t.Fatalf("check %+v", check)
	}
	in["tool_input"] = map[string]any{"command": "ls"}
	if got := js(Hook(h, "gate", in)); got != `{"hookSpecificOutput":{"additionalContext":"a nudge","hookEventName":"PreToolUse"}}` {
		t.Fatalf("note %s", got)
	}
	if got := js(Hook(h, "viewnudge", cli.Msg{"tool_use_id": "tu2"})); got != `{"hookSpecificOutput":{"additionalContext":"notices","hookEventName":"PostToolUse"}}` || done.ToolUseID != "tu2" {
		t.Fatalf("after %s %+v", got, done)
	}
	stopIn := cli.Msg{"stop_hook_active": true, "background_tasks": []any{1, 2}, "last_assistant_message": "Done."}
	if got := js(Hook(h, "view", stopIn)); got != `{"decision":"block","reason":"update the view"}` || !stop.Again || stop.Background != 2 || stop.LastText != "Done." {
		t.Fatalf("stop %s %+v", got, stop)
	}
	if Hook(h, "substop", cli.Msg{"agent_id": "ag"}) != nil || stopped != "ag" {
		t.Fatalf("substop %q", stopped)
	}
	if got := js(Hook(h, "compact", cli.Msg{})); got != `{"hookSpecificOutput":{"additionalContext":"c_1 open","hookEventName":"SessionStart"}}` {
		t.Fatalf("compact %s", got)
	}
	if Hook(cli.Handlers{}, "gate", in) != nil || Hook(h, "odd", in) != nil {
		t.Fatal("no handler or an unknown id is no opinion")
	}
}

func TestPermissionAnswers(t *testing.T) {
	var req cli.PermissionRequest
	h := cli.Handlers{Permission: func(r cli.PermissionRequest) cli.PermissionReply {
		req = r
		if r.Tool == "Bash" {
			return cli.Deny("no")
		}
		return cli.Allow(map[string]any{"answers": "x"})
	}}
	got := js(Permission(h, cli.Msg{"request_id": "r1", "tool_name": "Bash", "input": map[string]any{"command": "ls"}, "tool_use_id": "tu", "agent_id": "ag"}))
	if got != `{"behavior":"deny","message":"no"}` || req.ID != "r1" || req.ToolUseID != "tu" || req.Agent != "ag" || req.Input["command"] != "ls" {
		t.Fatalf("deny %s %+v", got, req)
	}
	if got := js(Permission(h, cli.Msg{"tool_name": "AskUserQuestion"})); got != `{"behavior":"allow","updatedInput":{"answers":"x"}}` {
		t.Fatalf("allow %s", got)
	}
}
