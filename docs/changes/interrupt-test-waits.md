# V0.interrupt-test-waits: the test that interrupts a pending question waits for the question, not for 100 ms

→ V0.90 (tests only). No rule change.

`TestInterruptCancelsPendingQuestion` (`internal/cli/claudecli/streamjson`) failed on a loaded host with "no cancel". It sent the message that makes the fake CLI ask, slept 100 ms, and interrupted. On a loaded host the interrupt came before the fake had started the turn. The fake drops such an interrupt, so nothing was cancelled.

1. The test interrupts when `OnCanUseTool` is called. The fake waits for the answer or an interrupt from before it writes the question, and the client has noted the request as open before it calls `OnCanUseTool`, so from there the interrupt always finds a question to cancel.
2. The callback gives no answer until the test ends, instead of sleeping 10 s.
3. It was the only sleep that stood in for a wait in `client_test.go`. The 5 s limits left there only stop a test that hangs.

Found on the way, not changed here: the client hands a permission request to a goroutine and its cancel to the reader, so a cancel that follows at once can reach the agent manager before the question is registered. The manager then ignores the cancel and opens the question, which nobody withdraws.
