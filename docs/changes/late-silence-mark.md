# V0.late-silence-mark: an agent that answers while Fyr is deciding it is silent is not left marked "not responding"

→ V0.143 (the watchdog), V0.153 (a start waits for the machine). No rule change.

**The situation.** An agent answers and its turn stays open. The thread says "Not responding", nothing takes that away, and Fyr later restarts the agent in the middle of what it waits for. Seen as `TestAnsweredTurnIsNotMarkedSilent` ("an answered turn was marked"), once, in a full test run on a very busy host. The test was right; the watchdog had two races.

1. **A late mark.** The look decided that the turn was silent, let go of the lock to ask about the host's pressure, and then marked. Output that came in between was followed by a mark, and only the next output clears a mark. An answered turn has no next output. The mark now looks again, under the lock, whether anything was said since. The check that a message was taken had the same gap and does the same for the message.
2. **Told in the wrong order.** The mark was set and then told to the engine, in two steps. Output in between cleared it and told "responding" first, so the engine kept the later "not responding" while the watchdog thought all was well, and nothing would clear it. The change and its telling are now one step per session, also when the process ends.

**A test with too short a deadline.** `TestGoneSessionStartsFreshNotPressure` ("a gone session waited for the machine") gave the fake CLI 2 s to start while the test says the host is under pressure. A healthy fresh start that takes longer waits for the machine, which is right. The test keeps the default deadline of a minute; a gone session taken for pressure would still say it waits at once, before any deadline.

**Proof.** `TestOutputDuringTheLookIsNotMarkedSilent` and `TestMarkAndRecoveryAreToldInOrder` make each order happen every time; both failed before the change. With the fresh start delayed to 2.3 s, the gone-session test failed with the reported message at the old deadline and passed at the default one.

Tests: `TestOutputDuringTheLookIsNotMarkedSilent`, `TestMarkAndRecoveryAreToldInOrder`, `TestMessageTakenDuringTheCheckIsNotMarked`.
