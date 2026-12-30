# V0.layout-debug-port: the browser tests let Chrome choose its debug port

→ V0.web-auth-hang-limit (3, the same for the sign-in test). Test only. No rule change.

**The flake.** A gate failed before its first layout check: "Chrome did not open its debug port 9696 within 60 s". `web/test/layout.e2e.mjs` drew the port from 9400 to 9799 without knowing whether it was free. `neutral.e2e.mjs` and the three scripts in `web/scripts` did the same.

**What gives this failure.** The old test was run against each candidate:

- The port held by a server that is not Chrome, which closes each connection or answers 404: exactly this message. Chrome does not exit; it runs on without a debug port.
- The port held by a server that never answers: no message at all, the test hung.
- The port held by another Chrome: worse, the test connected to that one and began its checks in it. A test run that is killed leaves its Chrome behind on such a port.
- A Chrome that starts after 62 s: also exactly this message.

So the message does not tell a taken port from a slow start, and the failed run kept no more than the message. A taken port is the likelier one: the layout test ran alone there, and seconds before it the sign-in test, whose Chrome chooses its own port, had started and passed on the same machine. Both are fixed.

**What changed.** `web/test/chrome-debug.mjs` is the one way to reach a started Chrome, for the three browser tests and the three scripts. Chrome is started with `--remote-debugging-port=0`, takes a free port and writes it to its fresh profile, where the test reads it: it can be no other Chrome's. The wait ends when the port is there or when Chrome exits; after 2 minutes it counts as hung. That is no budget: a passing run takes as long as before.
