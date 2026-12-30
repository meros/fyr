# V0.agent-test-hang-limits: the StopAll and agy turn tests fail when something hangs or happens too early, not when the machine is slow

→ V0.start-wait-flakes, V0.web-auth-hang-limit (the same rule for other tests). Tests only. No rule change.

**The flakes.** Two tests failed once each in a full test run on a busy host: `TestStopAllParallel` (`internal/agent`, "StopAll took 591ms across 4 sessions") and `TestACPUnsolicitedToolCompletionDoesNotSettleMidAnswer` (`internal/cli/agycli`, "timed out waiting for message on Out()").

**The cause is inferred, and the code is right.** Neither failure came back in repeated runs, alone or beside busy loops. A stall put in by hand gives both messages every time:

- `TestStopAllParallel` proved that sessions stop at the same time by a limit of 450 ms on the clock. 400 ms lost in the fake's Kill breaks it, though the four stops do run together.
- The agy test gave the first message 1 s. The message cannot be lost: the pipe, the emitter and the test's own channel all block and never drop. A reader held for 1.2 s breaks it.

Two more tests in the same file had the same defect, not yet seen to fail. The compaction test pushed a `tool_call` that had to be read within 40 ms of the `usage_update` before it. The reattached-turn test gave a note that must come only 240 ms.

**What changed.**

1. The fake session's Kill returns only when all four sessions are being killed. A StopAll that takes them one after another never returns.
2. In the agy turn and subagent tests, a wait for something that must come ends after 1 minute. That is when it counts as hung, not a budget.
3. "The turn stays open" was a window of 240 ms with no result in it, which also passes when the reader or the timer is late. `staysOpen` first waits until every pushed line is handled and checks that the settle timer is not armed. It keeps the window, and a message that is not a result no longer ends it early.
4. The compaction test makes the settle window long while its `tool_call` is on the way, and checks that the `tool_call` cancelled it.

**Proof.** With the same stalls, the old tests failed 3 of 3 and the new ones passed 5 of 5. The new tests still find the faults they are for: a StopAll that stops one session after another, a tool completion that arms the settle timer, and a `tool_call` that does not cancel it each fail them.
