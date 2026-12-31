package cli

import "time"

// Decision 0045 (2), what a session asks Fyr and
// waits for, as typed requests and replies. An adapter maps its protocol's
// permission request and hooks onto them; only claudecli knows Claude Code's
// hook names and hookSpecificOutput.

// PermissionRequest: the agent wants to use a tool and asks first.
type PermissionRequest struct {
	ID        string // the request's id in the protocol (Cancel names it)
	Tool      string
	Input     map[string]any
	ToolUseID string
	Agent     string // the subagent that asks, "" for the main agent
}

// PermissionReply is Fyr's answer.
type PermissionReply struct {
	Allow bool
	// Input is the tool's input to run with when allowed (an answered
	// question carries its answers here).
	Input map[string]any
	// Message tells the agent why, when denied.
	Message string
}

// Allow is a reply that runs the tool with input.
func Allow(input map[string]any) PermissionReply { return PermissionReply{Allow: true, Input: input} }

// Deny is a reply that refuses the tool call with a reason.
func Deny(why string) PermissionReply { return PermissionReply{Message: why} }

// ToolCheck: a tool call is about to run.
type ToolCheck struct {
	Tool      string
	Input     map[string]any
	ToolUseID string
	Agent     string // the subagent that calls it, "" for the main agent
	AgentType string
}

// Verdict is Fyr's answer before a tool call: Deny refuses it with that
// reason; Note, when it runs, is context the agent reads with its result.
type Verdict struct {
	Deny string
	Note string
}

// ToolDone: a tool call ended.
type ToolDone struct {
	ToolUseID string
	Agent     string
}

// StopCheck: the agent is about to end its turn.
type StopCheck struct {
	Agent string
	// Again: the agent stops after a Stop that Fyr already blocked.
	Again bool
	// Background is the number of background tasks still running.
	Background int
	// LastText is the agent's last words.
	LastText string
}

// Checkpoints are the callbacks a session asks its CLI to make, besides
// permissions (Initialize).
type Checkpoints struct {
	// BeforeTool: the tools to check before they run; none for no check.
	BeforeTool []string
	// BeforeToolTimeout is how long the CLI waits for the check before it
	// gives up on it; 0 is the CLI's own default. A check may hold a call
	// until Fyr admits it.
	BeforeToolTimeout time.Duration
	// AfterTool, Stop, Compacted and SubagentStop: call those handlers.
	AfterTool    bool
	Stop         bool
	Compacted    bool
	SubagentStop bool
}

// Handlers answer a session's callbacks; they run on their own goroutines.
// A nil handler is no opinion: a permission is allowed, a check passes.
type Handlers struct {
	Permission func(PermissionRequest) PermissionReply
	// Requested: the CLI asked for a permission, with this id. An adapter
	// calls it before anything that could Cancel the request can run, and
	// always calls Permission after it unless the process ended, on whatever
	// goroutine: so a Cancel that overtakes Permission is not lost
	// (V0.cancel-wins).
	Requested func(requestID string)
	// Cancel: the CLI withdrew the permission request with this id.
	Cancel     func(requestID string)
	BeforeTool func(ToolCheck) Verdict
	// AfterTool returns context for the agent, "" for none.
	AfterTool func(ToolDone) string
	// Stop returns a reason to go on instead of stopping, "" to let it stop.
	Stop         func(StopCheck) string
	SubagentStop func(agent string)
	// Compacted returns context for the agent after the CLI compacted its
	// conversation, "" for none.
	Compacted func() string
}
