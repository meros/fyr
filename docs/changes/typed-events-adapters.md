# V0.typed-events-adapters: sessions emit typed events, and agycli no longer fakes stream-json

→ decision 0045, step 3 of (5). Builds on V0.typed-events-callbacks.

**Why.** After steps 1 and 2 the agent read typed events, but every session still handed it claude stream-json maps. `agycli` built those maps out of ACP updates, and the agent translated them back.

1. **`Session.Events()` replaces `Out()`.** It delivers one `cli.Batch` per line the process wrote: the events, in order, and the runner's number of that line. The agent handles each batch and acks it by number (`runner.Link.HandledSeq`, V0.90).
2. **The translation lives in `claudecli`.** `claudecli.Translate` turns stream-json into events, and each claude session runs it over its client's output. Reading the stored content-block shape stays in `cli` (`cli.ReadMessage`), because that shape is Fyr's own log format (0045 (3)). `APIUsage` moves to `claudecli`.
3. **`agycli` emits events directly.** These include deliveries, the start of a session, the agent's messages (each starts the turn), tool results, background tasks, and the end of a turn with its usage. Nothing in it builds a stream-json map any more.
4. **Results are typed.**
   - `Launch.Result` hears a `cli.TurnEnded`, and `Prober.Probe` returns one.
   - `TurnEnded` carries `Turns` (the probe checks it).
   - `cli.UsageReader` is gone: each adapter puts the turn's usage on `TurnEnded`.
5. **The log is unchanged.** A block an adapter builds encodes as agy's maps did: a nil input is null, and `is_error` is always there. `agycli`'s `TestAgyMessagesLogAsBefore` pins that against what the old `trimMsg` wrote. `TestLogShapeIsUnchanged` still pins claude's side.
6. **Older tests still run.** The agy session tests read batches through a test-only helper that writes each one back as the stream-json map it replaced. The agent tests feed stream-json through `claudecli.Translate`.

**Not changed.** The claude client (`internal/claude`) still reads its own stream-json; it moves under `claudecli` in step 4.
