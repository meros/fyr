# 0045 Typed agent events: Fyr observes an agent through its own event types, and each CLI adapter translates its protocol into them

Date: 2026-12-01 · Status: proposed · Amends 0015 (the event stream row of "As built in slice 1"), 0035 (the Seams row) · Builds on 0003 (the fake CLI), 0020 (one reducer path), 0023 (the runner), 0041 (token usage)

## Context

0015 made the CLI adapter Fyr's seam to an agent CLI, and chose on purpose that the event stream a session emits is Claude Code's `stream-json`: with one CLI, its wire format was the cheapest observation format. `cli.Session.Out()` still carries `map[string]any` messages in that shape, and `cli` says so in its package comment.

A second adapter exists now (`agycli`, V0.agy-adapter), and the cost of that choice shows:

- **`internal/agent` reads Claude's wire format directly.** `turn.go` switches on `type` and `subtype` (`system/init`, `assistant`, `user`, `result`, `rate_limit_event`, `command_lifecycle`, `system/api_retry`, `system/task_*`, `system/background_tasks_changed`), walks `message.content` for `tool_use` and `tool_result` blocks, and reads `isSynthetic`, `parent_tool_use_id`, `is_error` and `duration_ms`. `digest.go` and `overhead.go` do the same; `overhead.go` parses Anthropic's `usage` object a second time, although `claudecli`'s usage reader already parses it.
- **Callbacks are Claude's too.** `hooks.go` registers Claude Code hooks by name (`PreToolUse` with a `Bash` matcher, `PostToolUse`, `Stop`, `SubagentStop`, `SessionStart` on `compact`) and answers with `hookSpecificOutput` objects; `decisions.go` answers `can_use_tool` with `{behavior, updatedInput, message}`. The quota reader gets the raw `rate_limit_info`.
- **`agycli` emulates all of it.** About 4.7k lines turn ACP into Claude's messages, invent `command_lifecycle` receipts, call `Hook("gate", …)` and read `hookSpecificOutput.permissionDecision` back. Every field `agent` starts to read is one more thing agy has to fake, and a field it fakes wrong fails silently.
- **0035's seam is not true.** It says only the runner and `internal/claude` know Claude Code's protocol. `internal/agent` knows it in depth, and `cli.TokenCount` makes `store` and `usage` import the CLI seam for a plain number type.

## Options

1. **Keep stream-json as the observation format** and document it. No work, but every adapter keeps translating into another CLI's wire format, and a Claude Code change to it reaches the engine.
2. **One flat event per thing** (text, tool call, tool result, …). Simple to switch on, but the conversation log stores a message with its blocks in order, the overhead meter counts per request (one assistant message), and a subagent's message is one unit. Flat events would have to be grouped again by every reader.
3. **Typed events, with a message event that carries typed blocks.** Fyr's own types for what it observes; the message keeps its blocks together, so the log, the digest and the overhead meter read one unit. Synchronous callbacks (a permission, a checkpoint before a tool call) stay callbacks with typed requests and replies.

## Decision

Option 3.

### 1. The event set

`internal/cli` defines the events. `Session.Events() <-chan Event` replaces `Out() <-chan Msg`; `Event` is a closed interface (an unexported method), one struct per kind:

| Event | Fields | Replaces (claude) | agy (ACP) |
|---|---|---|---|
| `SessionStarted` | `SessionID`, `Model` | `system/init` | `session/new` or `session/load` answered |
| `TurnStarted` | none | Fyr's rule in `turn.go`: the main agent's first `assistant` message or `system/init` | the prompt request is sent |
| `Delivery` | `MessageID`, `State` (queued, started, completed, cancelled) | `command_lifecycle` | its own queue, as today's emulated receipts |
| `Message` | `Role` (assistant, user), `Parent` (the subagent's tool call, "" for the main agent), `Synthetic`, `Blocks`, `Request *tokens.Count` | `assistant` and `user` | `session/update` chunks, collected per message as today |
| `TaskChanged` | `Task` (id, description, type, tool use, background, status, summary), `Phase` (started, progress, ended) | `system/task_started`, `task_progress`, `task_updated`, `task_notification` | not sent (ACP has no background tasks) |
| `BackgroundTasks` | the running task ids | `system/background_tasks_changed` | not sent |
| `RateLimit` | `Window`, `UsedPct`, `ResetsAt`, `Status` | `rate_limit_event.rate_limit_info` | its quota notice, when it has one |
| `Retry` | `Attempt`, `Delay`, `Reason` | `system/api_retry` | its retry notice |
| `TurnEnded` | `IsError`, `Text`, `Reason`, `Duration`, `Usage *UsageReport` | `result` | `session/prompt` answered, with the stop reason |

`Message.Blocks` are typed: `Text{Text}`, `ToolCall{ID, Name, Input}`, `ToolResult{ToolUseID, Content, IsError}`, `Image{MediaType, Data}`, and `Raw{JSON}` for a block the adapter does not type (a server tool, a citation), kept so nothing the log holds today is dropped. Thinking is not a block: the log never kept it (`trimMsg`) and nothing reads it.

Usage is not an event of its own. A count always belongs to something: the per-request count to the assistant `Message` it paid for (the overhead meter, 0041 (5)), the turn's report to `TurnEnded` (the ledger, 0041 (1)). An event of its own would need ordering rules that the field gets for free. `UsageReport` keeps today's meaning, cumulative or per turn by `Scope`; `overhead.go` reads `Message.Request` and stops parsing `usage`.

An adapter's native message that maps to no event is written to the session log and dropped. A new need is a new event kind, never a pass-through map.

### 2. Callbacks: typed requests and replies instead of hook objects

`Handlers` keeps its shape, with typed functions; `Initialize(ctx, hooks Msg)` takes the set of checkpoints Fyr wants instead of a Claude hook config:

| Callback | Request → reply | Replaces |
|---|---|---|
| `Permission` | `PermissionRequest{ID, Tool, Input, ToolUseID, Agent}` → `PermissionReply{Allow, Input, Message}` | `CanUseTool(Msg) Msg` with `{behavior, updatedInput, message}` |
| `Cancel` | request id | unchanged |
| `BeforeTool` | `ToolCheck{Tool, Input, ToolUseID, Agent, AgentType, Background}` → `Verdict{Deny, Note}` | `PreToolUse` and `hookSpecificOutput.permissionDecision` / `additionalContext` |
| `AfterTool` | `ToolUseID`, `Agent` → `Note` | `PostToolUse` (the view nudge, the feed) |
| `Stop` | `Agent` → `Block` (a reason, or "" to let it stop) | `Stop` with `{decision: block, reason}` |
| `SubagentStop` | `Agent` | `SubagentStop` |
| `Compacted` | none → `Note` | `SessionStart` with matcher `compact` |

`Checkpoints{BeforeTool []string (tool names, empty for none), AfterTool, Stop, Compacted bool}` is what a launch asks for. `claudecli` turns it into the hook config and callback ids it registers today and encodes each reply as `hookSpecificOutput`; that is the only place the names `PreToolUse` or `hookSpecificOutput` appear. `agycli` answers `BeforeTool` from its permission path (as it calls `Hook("gate")` now), `Stop` at the end of a prompt, and reports the checkpoints it cannot hold in `Caps.Checkpoints`; for those, the feed reaches the agent after the run, as it does for agy today.

`Launch.Result` and `Prober.Probe` return `TurnEnded` instead of a result `Msg`, and `UsageReader` goes away: the report is on the event.

### 3. Persisted conversation history: the stored shape stays, and Fyr owns it

The thread log keeps each message as an event of type `msg` whose data is today's `trimMsg` output: `{type, parent_tool_use_id, message: {role, content: [blocks]}}`, with blocks `text`, `tool_use`, `tool_result`, `image` and any other block verbatim. The web client (`conversation.ts`), the engine's turn list (`engine/turns.go`), the lean cut (`engine/lean.go`) and `core/runrequest.go` read that shape.

That shape stays byte for byte. `Message` and its blocks encode to it (`Raw` writes its JSON back unchanged), and decode from it. It is the content-block shape of Anthropic's Messages API, a public and stable format, and from here on it is Fyr's own record format documented in `internal/cli`, not "whatever the CLI prints". So:

- **No migration.** Nothing in the store is rewritten; the append-only log stays as it is.
- **Upgrade:** a log written before the change is read by the new readers unchanged.
- **Rollback:** a log written after the change is read by the old readers unchanged, because it is the same shape. A rollback (moving `deployable` back, or the launcher's own) loses no history.
- **Two formats on read** was the alternative. It keeps both readers in the web client forever, and a rollback after the first new-format write shows a hole in every thread that ran meanwhile.

The other persisted data is unaffected: the usage ledger stores `TokenCount` by its JSON tags, which keep their names when the type moves to `internal/tokens`; a CLI's own session transcripts (handover rung 1 and 2) stay the adapter's business; the runner keeps a process's raw output lines (0023), which only the adapter that owns the process reads on reattach, so a fyrd of either version reattaches to the same process.

A test pins both directions: golden `msg` events written by today's code (Claude and agy, with tool calls, results, an image, a cut result and an unknown block) decode into `Message` and encode back to the same bytes; and the new writer's output for a recorded session is compared with the golden file, which today's reader reads.

### 4. Where the protocol lives

- `internal/cli`: the events, blocks, requests and replies; no wire format.
- `internal/cli/claudecli`: the stream-json transport (today `internal/claude`) and the fake CLI (`internal/claude/fake`, 0003: tests still drive the real protocol), the translation into events, the hook encoding, the usage parsing.
- `internal/cli/agycli`: ACP into events directly; its stream-json emulation is deleted.
- `internal/tokens`: `Count` (today `cli.TokenCount`), `UsageReport` and `Num`; `store` and `usage` import it instead of `cli`.
- `internal/agent`, `engine`, `core`: Fyr's events and the stored `msg` shape only.

### 5. Order of work

Each step keeps `make test` green and ships on its own, with its own `docs/changes/` entry:

1. Define the events in `internal/cli`, and a translator from stream-json to events. It lives in `cli` for now, so both adapters' `Events()` can use it while agy still emits stream-json. Claude's translation is tested against recorded streams.
2. Move `agent`'s readers (`turn.go`, `digest.go`, `hooks.go`, `decisions.go`, `overhead.go`, the usage meter, the quota callback) onto the events and the typed callbacks. The golden log test lands here.
3. `agycli` emits events and answers the typed callbacks directly; its emulation is deleted, and the translator moves into `claudecli`.
4. `internal/claude` and its fake move under `internal/cli/claudecli`; the engine, front and runner tests that use the fake follow.
5. `TokenCount`, `UsageReport` and `Num` move to `internal/tokens`.

## Consequences

- 0015 "As built in slice 1", the CLI adapter row: the event stream is Fyr's typed events (this record), not the claude stream-json shape. The rest of 0015 stands.
- 0035's Seams row becomes true again: only `internal/cli/claudecli` knows Claude Code's protocol, flags, hooks and folders. `internal/agent` reads no vendor field.
- A third CLI is an adapter that maps its protocol onto the table in (1) and the callbacks in (2), and says in `Caps` which checkpoints and events it cannot give. Fyr already degrades for a missing checkpoint (the feed after the run) and for missing task events (no background row).
- The stored `msg` shape is now a contract. A change to it is a decision of its own and needs a reader for both shapes first.
- Cost: a translation layer in `claudecli` that did not exist, about the size of what `turn.go` and `digest.go` read today; in return `agycli` loses its emulation, which is larger.
