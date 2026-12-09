# V0.cli-conduct: each session says when it reads a message sent during a turn, and a message the agent has but cannot give back says "Next step"

→ decision 0048; amends V0.33 (decision 0009), SPEC 3.3.

**Why.** The owner's message during a run did different things on each CLI under one word. On `claude` "Waiting" meant the next tool boundary, with Cancel. On `agy` it meant the end of the whole turn. An `agy` that steers (V0.agy-prompt-steer) has the message at once and cannot give it back, so its Cancel could only fail.

1. **`reads` (`internal/cli`).** `cli.SessionStarted` carries `Reads`: `step` or `turn`. `claudecli` says `step`; `agycli` says `turn`.
2. **The thread keeps it.** `session` observations set `Thread.Conduct.Reads` when a session says it; a session that says nothing keeps what the thread knows, and a handover to another CLI replaces it. The DTO has `conduct: {reads}`.
3. **`accepted` delivery state.** `cli.Accepted` → `message.state {state: "accepted"}`. It is unread (`core.Unread`: sent, queued, accepted), so it stays in the outbox, counts for the outbox invariant, and a reattach does not queue it again. `thread.cancelMessage` answers 409 for it ("The agent already has this message and reads it at its next step") without asking the CLI.
4. **Fronts (desktop and phone, one `DeliveryLine`).** An `accepted` message says "Next step", with no Cancel and a title that says why. A `queued` one says "Waiting for the turn to end" when the session reads at the turn's end, else "Waiting" as before.

**Nothing appears by itself in a new way.** The words change in the quiet line under a message the owner sent; nothing takes the focus or changes the composer.

**Tests.** `internal/core/conduct_test.go` (the thread keeps what the session said; an accepted message stays unread), `internal/agent/conduct_test.go` (cancel refuses an accepted message without asking the CLI), the outbox fuzz in `thread_invariants_test.go` now draws `accepted`, `streamjson_test.go` (claude says `step`), `web/test/delivery.test.ts` (the words for each state and `reads`).
