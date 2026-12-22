# V0.authtest-link-backoff: a scratch install on a loaded machine redials its peers within a second, and binds no fixed port

→ V0.fix-flakes. No rule change.

`TestARevokedDeviceIsRefusedAtAnotherInstallThroughAThird` (`internal/testkit/authtest`) failed once in a full test run on a loaded machine: `a` had paired with `b` but did not learn `c` in the 30 s the test waits.

**The likely cause is the harness's link timing.** `a` learns `c` only by syncing with `b`, and a sync needs the link between them. The harness gave a dial 400 ms, which a TLS handshake on a loaded machine can exceed, and each failed dial doubled the wait before the next, from 50 ms towards five minutes. After some ten failures the next dial came later than the test waits, also when the machine had room again.

1. `linkMaxBackoffMillis` in fyrd's config caps the wait between dials. Absent, it is five minutes as before. The harness sets 1 s.
2. The harness gives a dial 2 s. A blocked dial still times out, in 2 s.
3. The harness sets `forwardPorts` to an empty list. The default 7450 to 7453 are fixed ports that parallel scratch installs, and a Fyr running on the machine, all tried to bind. That did not cause this failure; it filled the log.

**Numbers.** Busy loops alone (three per core) did not reproduce it: 0 of 8 runs failed with the old timing, 0 of 8 with the new. With every link dial delayed for an install's first 20 s, the old timing failed 2 of 4 runs with the same message (600 ms delay), and the new one 0 of 4. With a delay of 2.5 s, longer than the new dial limit, so that only the cap helps, it failed 0 of 4. The log of the original failure was cut off before the dials, so it does not prove the cause.
