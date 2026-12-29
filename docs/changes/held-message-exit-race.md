# V0.held-message-exit-race: a message held for an agent whose input is closed is not lost when that agent ends at the same moment

→ a bug fix and tests. No rule change.

**The flake.** `TestAdoptedClosedInputIsNotWrittenTo` (`internal/engine/unresponsive_test.go`) failed in a full run on a loaded host with `no message.state read`. Its background task was a real 2.5 s sleep, which made two races:

- When the steps before the send took longer than the sleep, the task had ended and the thread was never "not responding". Slowing the test on purpose gives this failure, but one line earlier than the reported one.
- In the reported run the thread was "not responding" in time and the task ended 2 s later. One 8 s wait then had to cover the rest of the sleep, the end of the process, the start of the next one and the read. Under heavy load that took up to 24 s, and no message was stuck. So the reported failure was most likely this wait running out; its log does not show each step.

**A real bug beside it.** Moving the task's end across the send left 2 of 320 messages "sent" for good, with no error. `deliver` marks the message as held and only then records it as sent. When the process ended in between, `redeliver` saw a message still pending and left it to its own `deliver`, which had already given it to the process that was gone. The same happened when the process ended between `ensure` and `deliver`'s lock.

**The fix.** The end of a process with a closed input waits for a `deliver` in flight before it hands over the held messages (`internal/agent/turn.go`), and a `deliver` that finds such a process gone takes the next one (`ensureOpen`, `internal/agent/outbox.go`). `TestMessageHeldAsTheProcessEndsIsDelivered` ends the process in that window; it fails every time without the fix.

**The tests.** The fake agent's `bgwait` takes a file to wait for, so the test ends the task. The closed-input test waits for each step in turn; no time limit is raised. `TestViewRefreshWaitsForBackgroundWork` had the first race with its 700 ms task, and `TestIdleStopWaitsForBackgroundWork` could pass on a slow host without an idle stop ever falling due while the task ran; both use the file now. `TestListSaysInputClosed` keeps its 60 s task, which it kills itself.
