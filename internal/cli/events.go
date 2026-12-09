package cli

import (
	"encoding/json"
	"github.com/meros/fyr/internal/tokens"
	"time"
)

// Decision 0045 (V0.typed-events-define): Fyr's own event types for what it
// observes of an agent session. An adapter translates its protocol into
// them; the engine reads no CLI's wire format.

// Batch is the events of one line a session's process wrote, in order.
// Seq is the runner's number of that line (V0.90), 0 when no runner holds
// the process; the consumer acks it when it handled the batch.
type Batch struct {
	Events []Event
	Seq    int64
}

// Event is one thing a session reported. The set is closed: the types below
// are all of it.
type Event interface{ event() }

// SessionStarted: the CLI named its session and model, and how the session
// takes a message sent while the agent works (decision 0048).
type SessionStarted struct {
	SessionID string
	Model     string
	// Reads is when a message sent during a turn reaches the agent; ""
	// when the adapter does not say.
	Reads Reads
}

// Reads is when a message sent during a turn reaches the agent (decision
// 0048): the owner's same press does this much on each CLI, and the fronts
// say which.
type Reads string

const (
	// ReadsAtStep: at the agent's next step, the end of the tool call or
	// reply it is on, in the same turn (claude's queue, decision 0009).
	ReadsAtStep Reads = "step"
	// ReadsAtTurnEnd: only once the whole turn ended, as the next turn.
	ReadsAtTurnEnd Reads = "turn"
)

// TurnStarted: the main agent began a turn. It may come more than once per
// turn; a reader treats a repeat as nothing.
type TurnStarted struct{}

// DeliveryState is where a message Fyr sent stands in the CLI's queue
// (decision 0009).
type DeliveryState string

const (
	Queued DeliveryState = "queued"
	// Accepted: the agent has the message and reads it at its next step,
	// and it can no longer be taken back (decision 0048): a prompt written
	// to an ACP agent that steers with it.
	Accepted  DeliveryState = "accepted"
	Started   DeliveryState = "started"
	Completed DeliveryState = "completed"
	Cancelled DeliveryState = "cancelled"
)

// Delivery: a message Fyr sent moved in the CLI's queue.
type Delivery struct {
	MessageID string
	State     DeliveryState
}

// Role is who wrote a Message.
type Role string

const (
	Assistant Role = "assistant"
	User      Role = "user"
)

// Message is one message of the conversation, its blocks in order.
type Message struct {
	Role Role
	// Parent is the tool call of the subagent that wrote it, "" for the
	// main agent.
	Parent string
	// Synthetic: the CLI wrote it itself (the Stop hook's reason, echoed).
	Synthetic bool
	// ID is the provider's request id of an assistant message: the
	// messages of one request share it.
	ID     string
	Blocks []Block
	// Request is what the request that wrote this assistant message used,
	// nil when the CLI does not say (V0.usage-overhead).
	Request *tokens.Count
	// Text is the whole content of a message whose content is a plain
	// string, not blocks (a synthetic message).
	Text string
	// typ, parent and role are the fields as read, kept for the log.
	typ, parent, role any
	read              bool
}

// TaskPhase is the part of a task's life an event reports.
type TaskPhase string

const (
	TaskStarted  TaskPhase = "started"
	TaskProgress TaskPhase = "progress"
	// TaskUpdated: the task's status changed; Status says to what.
	TaskUpdated TaskPhase = "updated"
	TaskEnded   TaskPhase = "ended"
)

// Task is a background task or a subagent as the CLI reports it.
type Task struct {
	ID          string
	Description string
	Type        string
	ToolUseID   string // the tool call that started it
	Background  bool
	// Status is the CLI's own word (running, completed, failed, killed, …).
	Status   string
	Summary  string
	LastTool string // the last tool it called (progress)
	ToolUses int    // progress; -1 when not reported
	Tokens   int    // progress; -1 when not reported
}

// TaskChanged: a task started, progressed, changed status or ended.
type TaskChanged struct {
	Phase TaskPhase
	Task  Task
}

// BackgroundTasks: the tasks running in the background now (all running,
// so their Status is left empty).
type BackgroundTasks struct {
	Tasks []Task
}

// RateWindow is one quota window a rate-limit report names.
type RateWindow struct {
	// Type is the CLI's own name for the window (five_hour, seven_day, …).
	Type string
	// Used is the fraction used, 0–1.
	Used     float64
	ResetsAt time.Time // zero when not said
}

// RateLimit: the provider reported where the account's quota stands.
type RateLimit struct {
	Status  string
	Windows []RateWindow
}

// Retry: the CLI waits for the provider and will try a request again.
type Retry struct {
	Attempt int
	Delay   time.Duration
	Error   string
}

// Command is one slash command or skill a session offers (SPEC 0.5 V0.79,
// V0.agy-skills-discovery).
type Command struct {
	Name         string
	Description  string
	ArgumentHint string
}

// Commands: the CLI announced its available slash commands and skills,
// including asynchronously after Initialize (V0.agy-skills-discovery).
type Commands struct {
	Commands []Command
}

// TurnEnded: a turn ended, cleanly or not.
type TurnEnded struct {
	IsError bool
	// Text is the turn's final words, or the error.
	Text string
	// Reason is the CLI's word for how it ended (success, error_max_turns, …).
	Reason   string
	Duration time.Duration
	// Turns is how many model turns it took, 0 when not said.
	Turns int
	// Usage is the turn's report, nil when the CLI gave none (decision 0041).
	Usage *tokens.Report
}

// StepStatus is where one step of the agent's plan stands (V0.agent-plan).
type StepStatus string

const (
	StepPending StepStatus = "pending"
	StepActive  StepStatus = "active"
	StepDone    StepStatus = "done"
)

// PlanStep is one step of the agent's plan.
type PlanStep struct {
	Text   string
	Status StepStatus
}

// Plan: the main agent's own list of steps, whole, as it stands now
// (V0.agent-plan). A CLI that keeps a to-do list or a plan (claude's
// TodoWrite, an ACP agent's plan update) reports it this way; no steps
// clears it.
type Plan struct {
	Steps []PlanStep
}

// StepStatusOf reads a CLI's own word for a step's state: pending,
// in_progress (or active) and completed (or done). An unknown word
// is pending.
func StepStatusOf(s string) StepStatus {
	switch s {
	case "in_progress", "active":
		return StepActive
	case "completed", "done", "complete":
		return StepDone
	}
	return StepPending
}

func (SessionStarted) event()  {}
func (Plan) event()            {}
func (TurnStarted) event()     {}
func (Delivery) event()        {}
func (Message) event()         {}
func (TaskChanged) event()     {}
func (BackgroundTasks) event() {}
func (RateLimit) event()       {}
func (Retry) event()           {}
func (Commands) event()        {}
func (TurnEnded) event()       {}

// Block is one part of a Message. The set is closed.
//
// The thread log keeps a message in the content-block shape of Anthropic's
// Messages API (decision 0045 (3)): a block encodes to {type: text | tool_use
// | tool_result | image | …}. A block read from that shape keeps its JSON and
// encodes to it byte for byte, so a log written before or after the change
// reads the same.
type Block interface {
	block()
	// JSON is the block as the log keeps it.
	JSON() json.RawMessage
}

// Text is the agent's words.
type Text struct {
	Text string
	raw  json.RawMessage
}

// Thinking is the model's reasoning. The log never keeps it.
type Thinking struct{ raw json.RawMessage }

// ToolCall is a call of a tool.
type ToolCall struct {
	ID    string
	Name  string
	Input map[string]any
	raw   json.RawMessage
}

// ToolResult is what a tool call returned.
type ToolResult struct {
	ToolUseID string
	IsError   bool
	// Text is the result as text: a string content, or its text parts.
	Text string
	raw  json.RawMessage
}

// Image is a picture in a message.
type Image struct {
	MediaType string
	Data      string // base64
	raw       json.RawMessage
}

// Other is a block Fyr does not read (a server tool call, a citation): kept
// so the log holds what it held before.
type Other struct {
	Type string
	raw  json.RawMessage
}

func (Text) block()       {}
func (Thinking) block()   {}
func (ToolCall) block()   {}
func (ToolResult) block() {}
func (Image) block()      {}
func (Other) block()      {}

func (b Text) JSON() json.RawMessage {
	return rawOr(b.raw, map[string]any{"type": "text", "text": b.Text})
}

func (b Thinking) JSON() json.RawMessage { return rawOr(b.raw, map[string]any{"type": "thinking"}) }

// A block an adapter builds encodes as agycli's messages always did (V0.typed-events-adapters):
// a nil input is null, and is_error is always there.

func (b ToolCall) JSON() json.RawMessage {
	return rawOr(b.raw, map[string]any{"type": "tool_use", "id": b.ID, "name": b.Name, "input": b.Input})
}

func (b ToolResult) JSON() json.RawMessage {
	return rawOr(b.raw, map[string]any{"type": "tool_result", "tool_use_id": b.ToolUseID, "content": b.Text, "is_error": b.IsError})
}

func (b Image) JSON() json.RawMessage {
	return rawOr(b.raw, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": b.MediaType, "data": b.Data}})
}

func (b Other) JSON() json.RawMessage { return rawOr(b.raw, map[string]any{"type": b.Type}) }

func rawOr(raw json.RawMessage, m map[string]any) json.RawMessage {
	if raw != nil {
		return raw
	}
	j, _ := json.Marshal(m)
	return j
}

// Content is the result's content as the log keeps it: a string, or the
// list of parts (text and images) a tool returned.
func (b ToolResult) Content() any {
	var m map[string]any
	if json.Unmarshal(b.JSON(), &m) != nil {
		return b.Text
	}
	return m["content"]
}

// Cut returns b with a string content longer than n cut to n bytes and a
// note (the log keeps results small; images are kept).
func (b ToolResult) Cut(n int) ToolResult {
	var m map[string]any
	if json.Unmarshal(b.JSON(), &m) != nil {
		return b
	}
	s, ok := m["content"].(string)
	if !ok || len(s) <= n {
		return b
	}
	m["content"] = s[:n] + "\n… (cut by Fyr)"
	b.raw, _ = json.Marshal(m)
	if len(b.Text) > n {
		b.Text = s[:n] + "\n… (cut by Fyr)"
	}
	return b
}

// LogData is the message as the thread log keeps it in a "msg" event:
// {type, parent_tool_use_id, message: {role, content}}, thinking left out
// and each tool result cut to cut bytes (0: not cut). The shape is the one
// the log has always held (decision 0045 (3)).
func (m Message) LogData(cut int) Msg {
	var parent any
	if m.Parent != "" {
		parent = m.Parent
	}
	var kept []any
	for _, b := range m.Blocks {
		switch x := b.(type) {
		case Thinking:
			continue
		case ToolResult:
			if cut > 0 {
				b = x.Cut(cut)
			}
		}
		var v any
		json.Unmarshal(b.JSON(), &v)
		kept = append(kept, v)
	}
	var typ, role any = string(m.Role), string(m.Role)
	if m.read {
		typ, parent, role = m.typ, m.parent, m.role
	}
	return Msg{"type": typ, "parent_tool_use_id": parent, "message": Msg{"role": role, "content": kept}}
}

// FromSubagent: a subagent wrote it, not the main agent.
func (m Message) FromSubagent() bool { return m.Parent != "" }

// PlainText is the message's text: the plain-string content, or its text
// blocks joined.
func (m Message) PlainText() string {
	if m.Text != "" {
		return m.Text
	}
	s := ""
	for _, b := range m.Blocks {
		if t, ok := b.(Text); ok {
			s += t.Text
		}
	}
	return s
}
