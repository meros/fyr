# V0.typed-events-define: Fyr's own agent event types in `internal/cli`, and the translation of claude's stream-json into them

→ decision 0045, step 1 of (5). Amends 0045 (1) in three details found while building it.

**Why.** `internal/agent` reads Claude Code's stream-json wire format directly, and `agycli` fakes that format for ACP. Decision 0045 replaces it with typed events. This first step adds the types and the translator, so later steps can move each reader over one at a time with the tests green. Nothing reads the events yet.

1. **The events** (`internal/cli/events.go`): `SessionStarted`, `TurnStarted`, `Delivery`, `Message`, `TaskChanged`, `BackgroundTasks`, `RateLimit`, `Retry` and `TurnEnded`, behind a closed `Event` interface. A `Message` holds typed blocks: `Text`, `Thinking`, `ToolCall`, `ToolResult`, `Image` and `Other`.
2. **The translator** (`internal/cli/streamjson.go`): `StreamJSON{Usage}.Translate(msg)` turns one stream-json message into its events, in the order the engine handles them today (a turn starts before the `init` or the main agent's message that starts it). It lives in `cli` while both adapters still emit stream-json, and moves into `claudecli` in step 3.
3. **The stored shape.** `Message.LogData(cut)` is the `msg` event the thread log keeps. A block read from the stream keeps its JSON, so the log stays byte for byte what `trimMsg` writes. A test checks this against a copy of `trimMsg`, with tool results, a cut result, images, unknown blocks and unknown fields. A block an adapter builds itself encodes to the same shape.
4. **One usage reader.** `cli.APIUsage` reads the API's usage object. `claudecli` uses it instead of its own `mainUsage`, and the translator uses it for `Message.Request`.

**Amends 0045 (1).**
- **Thinking is a block.** The digest shows "Thinking" while the model reasons, so it needs to see thinking blocks. The log still never keeps them.
- **Tasks have four phases**: started, progress, updated and ended. The CLI reports a status change (`task_updated`) apart from the end notice.
- **agy sends tasks too.** `agycli` reports its own background commands as tasks, so that row of the table holds for agy as well.
