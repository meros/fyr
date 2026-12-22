# V0.hold-cap-test-flake: the hold-cap test runs on a clock that stands still while the test works, so a busy host cannot let the cap run out early

→ V0.held-call-keeps-place, V0.heavy-hold-in-call. No rule change.

`TestHoldCapRefusalReallyKeepsThePlace` (`internal/engine/held_place_test.go`) failed once on a busy host with `the call was answered at once: {Deny:Heavy job (go test ./...): this host has no room for it yet, so it is queued ...}`.

**The cause is in the test.** It sets the hold cap to 50 ms of real time, waits until the call is held, takes the call's place away and expects the refusal at the cap to put it back. When the host stalls the test for longer than the cap, the order breaks in one of two ways: the call is already answered when the test first looks for it (the failure seen), or the place is taken after the refusal, which nothing puts back.

**The fix.** The test runs in a `testing/synctest` bubble. Its clock moves only when every goroutine of the test waits, so the cap runs out only once the test itself waits for the answer. The cap, the helper and the engine are unchanged.

The other test that shortens `HeavyHoldCap`, `TestHeavyHoldPastTheCapDeniesOnceAndTheGrantWakesOnce`, calls the gate directly and does nothing during the hold, so it has no such order to lose. The other held-call tests keep the 10 min default.

**Numbers.** With a real 60 ms stall put before the helper's first look, the test failed 10 of 20 runs before and 0 of 20 after; with the stall just before the place is taken, 20 of 20 before and 0 of 20 after. Under `-race -count=50 -cpu 1,2,4` beside 6 busy loops on 3 cores, it and the other held-call tests passed every run.
