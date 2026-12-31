# V0.ack-from-thaw: an agent gets its whole time to answer after a freeze ends, also when no check saw the freeze

→ SPEC 6.2a (claim 5). Amends V0.watchdog-guard-frozen (1) and (2).

**The situation.** Fyr's memory guard freezes a thread's job for a while and thaws it. The agent waited on that job, so it took no message and said nothing meanwhile. Right after the thaw, before it can catch up, the thread says "Agent not responding", and the automatic restart starts to count.

**The cause, in the product and not only in the test.** The check that a message was taken counted from the thaw only when one of its own looks had seen the freeze. Its first look comes a whole `AckTimeout` after the send. A freeze that began and ended before that look was never seen, and the count ran from the send. The silent-turn check had the same gap and a wider one: it looked again a whole `SilentAfter` after it saw a freeze, but then still counted from the last output, so it could mark a turn moments after the thaw.

It showed as a flaky test, `TestAckCheckWaitsWhileGuardFreezesTheJob` ("marked 10.6ms after the thaw, want a whole AckTimeout (30ms)"). On a busy host the first look, due 30 ms after the send, came later than the thaw at 120 ms.

**The change.**

1. The engine records on the thread when its last freeze ended (`thawedAt`), wherever a freeze ends while the agent's process lives on: a thaw, a kill of the frozen job, the end of its last task, the wake after a sleep, a restart of Fyr. With two freezes it is the end of the last one.
2. Both checks count from that time when it is later than the send or the last output. A look reads the freeze and its end together, so a thaw between two looks cannot be missed.

Not changed: how long a process may take, what holds the automatic restart, and a mark made before the freeze.

**Proof.** Beside 32 busy loops on 8 cores, the old test failed 17 of 800 runs before the change and 0 of 800 after. The new tests make both cases happen every time with no load, and failed before the change. A late timer can only mark later, so load cannot fail them.

Tests: `TestAckCheckCountsFromAThawItNeverSaw`, `TestSilenceCountsFromTheThaw`, `TestAckCheckWaitsWhileGuardFreezesTheJob`, and the thaw times in `internal/core/attention_frozen_test.go`.
