# V0.peerlink-removal-test-flake: the removal test waits until both sides have dropped the closed link before it brings the link back

→ V0.174 (3), V0.fix-flakes. No rule change.

`TestRemovalClosesTheLinkAndItsStreams` (`internal/peerlink/mesh_test.go`) failed now and then in its second direction, on the first request from `b`, with `unexpected EOF` or `http2: client conn not usable`.

**The cause is in the test.** `a` removes `b`, waits until `a` shows it removed, adds `b` back and waits until both sides are up. `b` learns of the closed link from the connection, a moment after `a`. Until then `b`'s `Up` is still the old link's, so "up again" could pass on it and the next request went out on a dead link. The test now waits until `b` is down before `a` adds it back. `a` refuses `b`'s dials while `b` is not a member, so `b` stays down until then, and "up again" can only mean a new link.

**Numbers.** With a 300 ms delay put before a side drops a closed link, the test failed 8 of 20 runs before and 0 of 20 after. Without the delay, 1500 of 1500 passed beside 16 busy loops on 8 cores.
