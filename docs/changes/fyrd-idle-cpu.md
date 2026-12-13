# V0.fyrd-idle-cpu: fyrd spends less CPU while nothing changes

(1) **Why.** On a host where nothing changed, `fyrd serve` used 3 to 5 % of a core. A 60 s CPU profile from the live process (V0.fyrd-pprof) showed where it went. Shares of fyrd's own CPU, rounded:

| Share | Where | Cause |
|---|---|---|
| 18 % | `stream.Serve` | each SSE stream (browsers, peer links) decoded every thread frame twice, then diffed and encoded its own patch |
| 13 % | `cgroup.(*Services).findServices` → `heavy.(*Services).Match` | the service patterns ran over every process's command line on every 5 s tick, again for each process's ancestors. An agent's command line is about 50 kB |
| 11 % | `front.(*Front).take` | the front decoded a host's thread, encoded it, decoded that again for its header, decoded it once more to add `host` and encoded it again, and decoded the previous version to compare one field |
| 7 % | `sweep.(*Temps).sweepFiles` | every minute it listed every project folder under the temp folder (thousands: one per worktree ever used) |
| 6 % | `roster.(*Roster).Merge` | each sync checked the ed25519 signature of every statement, including the ones it already held |

(2) **What.**
- **Thread frames are decoded once** (`internal/stream/thread.go`). A hub frame carries a shared `*stream.Thread`: the frame decoded once on first use, plus the patch frame against each previous frame, made once and keyed by that frame's sequence number, so no frame keeps an older one alive. Streams that had the same previous frame share one diff and one encode. The front hands over the map it already decoded (`Hub.PublishThread`). Neither the map nor its values change after they are published: the front copies the top level to add `host`, and merge patches copy as they apply.
- **The front reads a thread once.** `take` builds the stored doc's header from the map instead of decoding again. It decodes the previous version only when `attention.state` changed, which is all the push compares.
- **Service matches are memoized** per pattern set, keyed by a hash of the command line (at most 4096 entries, so a long command line is never kept). An edit to the patterns makes a new set, which starts with an empty memo. `findServices` checks each process once, not once more for each descendant. `agentShell` reads only the first three fields of a command line instead of splitting all of it.
- **The scratch sweep lists the temp folder only when a session fell asleep since the last pass.** Each asleep session is handled once. A session that wakes is forgotten, so its next sleep is swept again.
- **Roster merge skips held statements** before the signature check. `addLocked` refused them anyway, so the outcome is the same.

(3) **Measured.** Before: 60 s profile of build f1321981 on a busy host, 2.02 s of CPU (3.4 % of a core), with the shares above. After: see the PR. The profile of the build that carries this change is taken after it deploys.

Tests: `internal/stream/thread_test.go`, `internal/heavy/service_test.go` (`TestServicesMatchMemoFollowsAnEdit`), `internal/sweep/temps_test.go` (`TestScratchSweepListsTheTempFolderOncePerSleep`). The existing stream, front, roster and cgroup tests cover the unchanged behavior.
