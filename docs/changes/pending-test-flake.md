# V0.pending-test-flake: the concurrent test of `clikit.Pending` gives each request its own id

→ V0.fix-flakes; test only, amends no rule.

**The flake.** Under load, `TestPendingConcurrentResolveAndClose` (`internal/cli/clikit/clikit_test.go`) could hang until the test timeout. Its 8 goroutines all registered the id `req`. When B registered between A's `Register` and A's `Resolve`, B's entry replaced A's, A's `Resolve` delivered to B's channel, and A then waited on a channel that was no longer in the map, so neither `Resolve` nor `Close` could reach it.

**Not a fault of `Pending`.** Every caller (`streamjson.Client.Request`, `acpSession.writeRequest`, the pi `session.send`) takes its id from that `Pending`'s own `Next`, an atomic counter, so no id is reused while it is in flight. `Pending` is unchanged.

**Fix.** Each goroutine uses its own id. The test now also checks what it was written for: a request that `Resolve` found gets its own answer, and any other gets a closed channel from `Close`.

**Numbers.** Beside 16 busy loops on 8 cores, in runs of `-count=50`: before, 3 of 20 runs hung; after, 0 of 20 (1000 iterations of the test).
