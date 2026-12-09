# V0.agy-prompt-steer: on agy 1.5 and later, a message sent during a turn steers that turn at once, instead of waiting for the turn to end

→ decision 0048, V0.cli-conduct; amends V0.agy-adapter (2), V0.agy-reattach-queue, V0.agy-reactive-wakeup.

**Why.** The adapter held a message sent during an `agy` turn until the whole turn ended, so steering an `agy` run did nothing until it was over. The owner's only other way in was Stop, whose `session/cancel` also ends the agent's running commands.

**What agy does (measured on 1.5.26 over `agy acp --stdio`).** A second `session/prompt` written while one is open is a steer:
- agy answers the open prompt `{stopReason: end_turn}` within about 10 ms, with no usage;
- running commands keep running, and the turn goes on under the new prompt;
- agy finishes the step it is on first: in one run the reply it was writing went on for 10 s before it followed the steer;
- each step ends with `usage_update`; the new prompt's answer (with the turn's usage) is the end of the turn.

T3 Code (pingdotgg/t3code) steers agy the same way and gates it on 1.5.0, where the 1.4 harness queues instead.

**The change (`internal/cli/agycli`).**

1. **Gate.** `Initialize` reads `agentInfo.version`; 1.5.0 and later steer (`SteersWithPrompt`). The session says `reads: step` then, else `turn` (decision 0048). A reattached session does not shake hands again: `cli.ReattachState.Reads` brings what the thread kept.
2. **Steer.** `SendUser` during a turn reports the message `accepted` and writes it as another `session/prompt` at once (no Cancel: ACP cannot take a prompt back). `accepted` goes out before the write, so the step that reads it can never be reported first; `-count=40` under load caught that order with the report after the write. It still queues behind a queued message, and a `/command` still queues, since the agent runs it as a turn of its own.
3. **One end per turn.** Every prompt is numbered, and the number and the write happen under one lock (`promptMu`), so the newest number is the last prompt the agent got. Only the newest prompt's answer ends the turn; an older one is acked (`HandledSeq`) and ends nothing. The result carries every message of the turn as completed.
4. **Read at the next step.** A `usage_update` while a steer is accepted ends the step: the reply so far is flushed as its own message, so it stands before the steer. The next output (text, thinking or a new tool call) is the step that read it: the steer becomes `started` (read).
5. **A turn the agent started by itself** (V0.agy-reactive-wakeup), or one begun before a restart: the steer becomes its prompt, the settle timer is cancelled, and its answer ends the turn; a pre-restart prompt's late answer ends nothing (`finishReattachedTurn`, as V0.agy-reattach-settle (2) already made it). This case is built from the protocol, not measured: a wake turn could not be produced on demand.
6. **Stop** is unchanged: `session/cancel`, and the newest prompt answers `cancelled`.

**Tests.** The fake agy plays a version (`FYR_FAKE_AGY_VERSION`) and a `steerable` turn that does what 1.5.26 does. `TestACPSteerReadsAtTheNextStep`: one result, no cancel, `accepted → started → completed`, the two replies apart, the steer's usage kept, `reads: step`. `TestACPOldAgyQueuesInsteadOfSteering`: 1.4 queues and says `reads: turn`. `TestSteersWithPrompt`: the version gate. `TestACPQueueCancelAndInterrupt` now plays 1.4. All of them with `-race -count=40` beside four busy loops: no failure.
