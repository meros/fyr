# V0.agy-quota-background: the Antigravity quota read backs off when it runs out of time, runs at background weight in the agents' slice, and takes its MCP servers with it

→ amends V0.agy-quota; uses V0.agents-unit and V0.probe-scope.

Why, seen on a loaded host: every `agy -p /usage` read ran out of its 20 s (`cliFetchLimit`), and fyrd's log said `Antigravity did not report its usage in time` every one to two minutes. A timeout counted as a transient failure, so the next read came `retryShort` (1 min) later, not after the 5 min TTL. A host too loaded for agy to answer in 20 s got another 20 s run about every two minutes. agy also starts every MCP server in the user's config on each run (here one Node server, about 150 MB). All of it ran in fyrd's own unit, at the interactive weight, not with the agents. On an idle host the same read takes about 2 s (0.8 s CPU, 260 MB peak RSS) and works. The CLI has no flag or setting that leaves the MCP servers out (`--settings` refuses every MCP key, and `agy usage` starts them too), so the read is made harmless instead of cheaper.

1. **A read that runs out of time backs off (`internal/quota`).** A timed-out Antigravity read is the new class `errSlow`, no longer transient. The next read waits `Backoff` (5, 10, 20, then 30 min) instead of one minute. A successful read resets the wait. The card still shows `Antigravity did not report its usage in time`, and the last windows stay as stale.
2. **The read runs at background weight in the agents' slice (`internal/cgroup`, `cmd/fyrd`).** In the scope layout, fyrd starts the read through `systemd-run --scope` in its own `fyr-agent-probe-quota-<pid>-<n>.scope` under `fyr-agents.slice`, at `CPUWeight=10`, a tenth of a thread's weight (`Tree.BackgroundWrap`, `quota.Service.Place`). The name is a probe scope, so the polkit rule allows it and no thread reads it as its own (V0.probe-scope). In the unit layout, and without a cgroup tree, the read stays where fyrd runs, as before.
3. **A timeout ends what agy started (`internal/quota`, `internal/cli/agycli`).** The read starts with `proc.Command`: its own process group, killed whole when its time is up, with `Wait` bounded. Before, only `agy` was killed, and an MCP server that does not exit when its stdin closes outlived it.

Measured on host-a (one read, idle host): before and after are the same 2 s, 0.8 s CPU and 260 MB, because the cost comes from agy itself. What changes is the effect under load. A timeout used to bring another 20 s run a minute later; now the next read waits 5 min, then 10, 20 and 30 min. The read also no longer runs at fyrd's interactive weight.

Tests: `internal/quota/agy_background_test.go` (TestAgySlowReadBacksOff, TestAgyReadRunsWherePlaceSays, TestAgyReadTimeoutEndsWhatAgyStarted), `internal/cgroup/probe_scope_test.go` (TestBackgroundWrapStartsAProbeScopeAtBackgroundWeight).

*Amended by V0.work-out-of-fyrd: a project's code that fyrd starts gets such a scope too, at a thread's weight.*
