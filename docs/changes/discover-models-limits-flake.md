# V0.discover-models-limits-flake: TestFetchModelsLimits scopes its short timeout to /slow and blocks on context cancellation

→ V0.120; test only, amends no rule.

**The flake.** Under parallel `make test` load, `TestFetchModelsLimits` (`internal/provider/discover_test.go`) failed with `same-host redirect: 127.0.0.1:<port>/old/v1/models: no answer in 100ms []`. The test constructed `lim := fetchLimits{Timeout: 100 * time.Millisecond}` to exercise the timeout limit on `/slow`, then reused that 100 ms budget for every other check in the test, including the happy-path same-host redirect check (two loopback HTTP roundtrips). Under heavy scheduler contention those two roundtrips exceed 100 ms. The other error cases (`/big`, `/away`, `/echo`) also ran under the 100 ms timeout and checked only `err != nil`, so a timeout under load could pass them without exercising the 2 MB size limit, cross-host redirect refusal, or 401 redaction. In addition, `/slow` used `time.Sleep(300 * time.Millisecond)` instead of blocking on request cancellation, racing wall time against the client timeout and making `srv.Close()` wait out the remaining ~200 ms on every run.

**Fix.**

1. **`/slow` blocks on cancellation.** The `/slow` handler now waits on `select { case <-r.Context().Done(): case <-done: }` with `done` closed before `srv.Close()`, so it never answers before the client timeout fires and exits immediately once the client disconnects or the test tears down.
2. **Per-case limits and error assertions.** Only `/slow` sets a short timeout (`fetchLimits{Timeout: 50 * time.Millisecond}`); `/big`, `/away`, `/echo`, and the same-host redirect check use the default `fetchLimits{}` (15 s). Each error case now asserts its specific failure text (`over 2 MB`, `no answer in 50ms`, `redirect to another host refused`, `answered 401`) alongside the key-redaction check.
3. **Handler set at server creation.** The same-host redirect `httptest.Server` receives its handler directly in `httptest.NewServer(...)` instead of mutating `Config.Handler` after start.

**Numbers.** Before: passed 50/50 alone (15.35 s), 50/50 beside 16 CPU busy loops (18.51 s), and 50/50 beside 32 busy loops (22.11 s); beside 64 busy loops, a 50-iteration run reproduced the exact failure (`discover_test.go:102: same-host redirect: ...: no answer in 100ms []`, 23.68 s). After: passed 50/50 alone (8.67 s), 100/100 beside 64 busy loops (56.93 s), and 50/50 with `-race` beside 16 busy loops (34.15 s).

Tests: `internal/provider/discover_test.go` (`TestFetchModelsLimits`).
