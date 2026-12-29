# V0.start-wait-flakes: the launcher and slow-start tests wait for the state they need, not for a time in which it should have come

→ V0.153 (a start waits for the machine), #148 (probation), V0.failed-start-retry-flake (the same family). Tests and the fake CLI only. No rule change.

**The flakes.** `TestLauncherPromotesNext` (`current=a previous=a`) and `TestSlowStartWaitsUnderPressure` (`timeout waiting for waiting for the machine`) each failed once in a full test run at a load average of about 25.

**The launcher test.** The launcher points `current` at the new build and then starts its process; probation counts from that start. The test counted probation + 300 ms from the moment the link changed. When the process started more than 300 ms after the link, the stop file came inside probation, the build exited 0 there, and the launcher rolled it back, as it should. A build that starts in time but is slow to become ready does no harm: that time is already part of its probation.

**The slow-start test.** The fake CLI answered by itself after 1200 ms and the deadline was 300 ms, so the wait was visible for about 900 ms. A test that did not get to look in that time found a thread that had already answered.

**The code is right** in both cases.

1. `TestLauncherPromotesNext` stops the build when the launcher has written `probation-ok`, as the two probation-ok tests did; the three share one helper, which has no time limit of its own. The test also makes the late start happen every time.
2. The fake CLI can hold its answer: while `FYR_FAKE_INIT_DELAY_FILE` says `hold` it does not answer initialize. `TestSlowStartWaitsUnderPressure` and `TestMessageShowsWhileStartWaits` (the same defect, with 1500 ms) let it answer once they have seen the wait. `TestSlowStartFailsOnCalmHost` holds it for good, so a late deadline cannot turn into a success.

**Proof.** With the new build's process start delayed by 600 ms, the old launcher test failed 3 of 3 with the reported message; with only its readiness delayed by 1 s it passed 3 of 3. With the test's first look delayed by 2 s, the old slow-start test failed 3 of 3 with the reported message.
The new tests pass with the same two delays, and 50 of 50 each beside 6 busy loops at a load average of about 50.
