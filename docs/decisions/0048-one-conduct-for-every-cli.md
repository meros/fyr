# 0048 One conduct for every CLI

Date: 2026-12-09 · Status: accepted · Spec: 3.3, 0.5 V0.33 · Builds on 0009, 0015, 0045

**Context.** Fyr runs more than one agent CLI (`claude`, `agy`), and the owner should be able to switch between them without learning each one. Decision 0045 gave Fyr its own event types, so the engine reads no CLI's wire format, and 0015 made a provider a CLI adapter. What stayed per CLI is behaviour: the same press does different things, and the fronts could not tell.

The clearest case is a message sent while the agent works. `claude` takes it in at the next tool boundary, and it can be cancelled until then (0009). `agy` before 1.5 is sent the message only once the whole turn ended. `agy` 1.5 and later reads a second `session/prompt` sent during a turn as a steer: it answers the first prompt `end_turn` at once, finishes the step it is on (the reply it is writing, or the tool call it waits on), and then carries the turn on under the new prompt, with its commands still running (measured on 1.5.26). ACP has no way to take a prompt back. All three showed the same word, "Waiting", with the same Cancel button.

**Options.**

1. One lowest common behaviour: queue every message until the turn ends on every CLI. Familiar, but throws away claude's steering, the reason the owner writes during a run.
2. Per-CLI screens and words. Granular, but nothing is familiar and every front grows a branch per CLI.
3. The same controls everywhere, and each session declares what they do on it as data. The engine applies it, and the fronts say it in the same place in the same words.

**Decision.** Option 3: a session's *conduct*.

1. **The controls are the same on every CLI:** send, cancel a message, Stop, answer, hand over. No front branches on which CLI runs.
2. **A session says what they do, as data in Fyr's own events (0045).** The adapter knows it, often only after the CLI answered (a version, a capability), so the session says it, not the adapter's static `Caps`. It goes on the thread (`conduct`), so every front reads the same.
3. **Delivery states say what can still happen to a message.** `sent` → `queued` (waits, can be cancelled) → `accepted` (the agent has it and reads it at its next step; it can no longer be cancelled) → `read`; or `cancelled`, `lost`. A CLI reports the states it has; `accepted` is new here.
4. **What differs is said, not hidden.** A conduct field exists only for a difference the owner feels and that was measured on the CLI, and its words in the fronts say the consequence ("Waiting for the turn to end", "Next step"), not the CLI's name.
5. **A field the session does not say keeps today's behaviour and words**, so an adapter adds fields one at a time.

The first field is `reads`: when a message sent during a turn reaches the agent, `step` (at its next step, in the same turn) or `turn` (as the next turn). `claude` says `step`; `agy` says `turn` until its adapter steers (V0.agy-prompt-steer), then `step` from 1.5.

**Consequences.**

- The fronts show "Waiting for the turn to end" for a message an `agy` session queues, and "Next step" with no Cancel for one the agent already has.
- `thread.cancelMessage` refuses an `accepted` message itself (409) without asking the CLI.
- A restart that reattaches to a live process does not send an `accepted` message again (the agent has it); a process that dies takes it with it, and it becomes `lost` like any unread message.
- Candidates for later fields, each to be measured first: what Stop also ends (claude's interrupt kills background agents and commands, V0.stop-ends-background; agy's `session/cancel` is still to be measured), whether a message moves a long foreground command to the background (claude only, V0.background-on-message), and whether the end of a turn is reported or inferred (agy's own wake turns, V0.agy-reactive-wakeup).
