# V0.typed-events-readers: the agent reads typed events, not stream-json

→ decision 0045, step 2 of (5), first half: the readers. The typed callbacks (hooks and permissions) are the next change. Builds on V0.typed-events-define.

**Why.** `internal/agent` switched on stream-json's `type` and `subtype` and walked `message.content` by hand, in nine places. Each one was a field `agycli` had to fake.

1. **One entry point.** `handle` turns each stream message into events through `cli.StreamJSON`, and `on` handles them by type. A run starts on `TurnStarted`; a subagent's message brings none, as before (V0.stop-ends-background).
2. **The readers take typed values.**
   - `digest.feed`, `noteCalls`, `noteForced`, `noteLastText`, `toolResults`, `noteRefusals` and `ovMessage` take a `cli.Message` and switch on block types.
   - `taskFrom` and `taskList` take `TaskChanged` and `BackgroundTasks`.
   - The end of a turn reads `TurnEnded`. Its usage report comes from the thread's adapter reader, which is looked up only when a result arrives.
3. **Overhead reads the request's counts.** It takes `Message.Request`, which `cli.APIUsage` parsed. It no longer parses the API's usage object itself.
4. **Typed rate limits.** `Config.OnRateLimit` and `quota.Service.Observe` take a `cli.RateLimit`, and the quota maps window types to its own names as before. The result waiters (`send`'s channel, the handover brief) get a `cli.TurnEnded`.
5. **The log shape is pinned.** `testdata/logshape/log.golden.jsonl` is what the old `trimMsg` wrote for a recorded stream of claude and agy messages. It includes thinking, a cut result, a subagent's image result, server-tool blocks, a synthetic message and an error result. `TestLogShapeIsUnchanged` feeds the stream through the agent and compares every logged `msg` event byte for byte. A log written before the change therefore reads the same after it, and a log written after reads the same in a build rolled back to before it (0045 (3)).

**Small differences.**
- A `rate_limit_event` whose `unifiedWindows` hold only window names Fyr does not know no longer falls back to its `rateLimitType`. No CLI sends that today.
- A result with no `duration_ms` and one that reports `0` both log `durationMs` as null.
