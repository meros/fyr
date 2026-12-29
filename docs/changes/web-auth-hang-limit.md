# V0.web-auth-hang-limit: the sign-in browser test fails when it hangs, not when the machine is slow

→ V0.scratch-host-no-agent (3, the same rule for the engine tests), V0.passkey-step-up. Test only. No rule change.

**The flake.** `web/test/auth.e2e.mjs`, phase 2, failed once in 16 runs at a load average of 50 to 100: "timed out waiting for desktop: the tablet to go in once Allow was pressed". The next check, that the front holds the passkey's confirmation, passed. The same run later hit the test's own limit of 240 s.

**The client is right, and the step was slow.** Allow is a chain: the refusal, the passkey, the confirmation, Allow again, the waiting page's next look (every 2 s), and the app's whole start on the tablet. 30 s was allowed for all of it. It takes about 2 s on a quiet machine. Beside 32 busy loops, with four of these steps at once, it took up to 16.7 s, every link longer and none lost.

A lost reply was looked for first. Each reply of both pages was held for good or failed, one at a time. A held reply to the refused Allow, the challenge or the confirmation ends with the client's own limit of 30 s, and the next press lets the tablet in. After a lost app file the tablet's page stays empty, as any page does. No run under load lost a reply.

**What changed.**

1. A wait ends after 2 minutes. That is when it counts as hung, not a budget: a wait returns as soon as the state is there, so a passing run takes as long as before. The limits of 20 and 30 s are gone.
2. The run's own limit is 10 minutes (it was 240 s), inside the gate's 30. When it ends a run it says what was waited for.
3. Chrome picks its debug port itself. The test drew one from 9800 to 10199, which could be taken, and could be 10080, which `fetch` refuses to open: that run waited 60 s and failed.

**Proof.** With only the two pages' CPU throttled (Chrome's own setting, 800 times), the old test failed on desktop and phone with the reported lines: the timeout, then the passed confirmation, then the run's limit of 240 s. The new test passes there; the step took 109 and 120 s. At half that throttle the old test passes too.
