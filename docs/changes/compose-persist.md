# V0.compose-persist: detached compose projects keep their thread across a fyrd restart

→ #541, V0.persist-runtime-state, V0.survive-update, V0.services-not-jobs.

(1) **The cause.** `Services.compose` (`internal/cgroup/services.go`) kept each thread's started compose projects (`docker compose up -d`) in memory only. Detached containers outlive `fyrd`, so after a restart they no longer belonged to their thread: admission reserved no memory for them and the thread received no container notice (`Services.noticed` already survived a restart under `service-noticed` since V0.survive-update).

(2) **What is kept.** `Services.compose` is kept in the store's KV table under `service-compose` (`thread -> project -> startedAt`). It is written when `Bash` records a compose `up` or removes one on `down`/`stop`/`kill`/`rm`, and when `Tick` prunes entries. `Bash` loads the stored map before mutating it so a command arriving before the first tick never drops another thread's projects.

(3) **Pruning and expiry.** An entry's lifetime is bounded by its thread and containers:
- `down`, `stop`, `kill` or `rm` removes the project at once.
- On `Tick`, a project with no running container past `composeGrace` (2 min) is dropped and saved.
- On `Tick`, a thread that is no longer alive (settled, archived or unknown, checked via `Services.Alive`) has its compose projects dropped and saved without querying docker.
- Empty thread maps are removed, and an empty table clears `service-compose`.
- Expired `service-noticed` entries (`>= serviceNoticeEvery`) are dropped on load as well as on save.

(4) **Wait reasons.** `Sampler.detect` names every thread with published services, including an idle thread whose only services are detached compose containers after a restart, so admission wait reasons still show the thread's project name.

Tests: `internal/cgroup/compose_persist_test.go` (`TestComposeProjectsSurviveRestart`, `TestComposeProjectsPrunedWhenStoppedOrSettled`, `TestComposeBashBeforeTickPreservesPersisted`, `TestServiceNoticeDropsExpiredOnLoad`), `internal/cgroup/persist_test.go` (`TestServiceNoticeSurvivesRestart`).
