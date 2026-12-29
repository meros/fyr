# V0.start-survives-update: an update while an agent starts never costs the thread its message

→ amends V0.first-message-restart (SPEC 3.3, Restart). Issue #1300.

**Situation.** The owner, or Fyr, wrote to a thread whose agent was not running, and Fyr updated itself before the agent had started. The thread showed a red "Could not start the agent", and the message waited for a press on Retry, although nothing was wrong.

**Why.** With the runner an update waits for no thread, so it can come during a start (seconds, more on a loaded host). Fyr's stop cancels a start in flight. The delivery that waited for it took the cancel for a start that failed: it marked the message `lost` and failed the run. The next Fyr delivers every `pending` message, but this one was no longer in the outbox.

1. **A start cut by Fyr's stop is not a failure.** From the moment Fyr begins to stop, a start that ends in an error leaves its message `pending`, with no `lost` and no ended run. The next Fyr starts the agent and delivers the same message, once. The update still waits for no start.
2. **What was written decides.** A delivery that reaches a running process after Fyr began to let go of it writes nothing and stays pending. A delivery under way ends first: Fyr's stop waits for it, at most 5 s.
3. **The owner's Stop holds.** A Stop during a start goes before the shutdown: the message is withdrawn, and Fyr's stop waits (the same 5 s) until that is recorded, so the next Fyr does not bring it back.
4. **A process restart (V0.143)** cut in the same way leaves its unread messages pending; before, each was `lost`.
5. **A handover** cut in the same way no longer says that the target could not start: the next Fyr ends it with "Fyr restarted during the handover", as SPEC 3.3 has it. The message that asks the old agent for a brief is withdrawn, for nobody waits for the reply.
6. **A real failure shows.** An agent that cannot start fails in the next Fyr, after one try. An error that comes while Fyr stops counts as the stop's, so it is seen one start later.

Tests: `internal/agent/start_shutdown_test.go`, `internal/engine/start_update_test.go`.
