# V0.deploy-seen-persist: held and waiting deploy asks survive a fyrd restart without repeating their "Not auto-approved" or wait lines

→ #539, V0.111, V0.persist-runtime-state, V0.survive-update.

(1) **The cause.** `Engine.deploySeen` lived only in memory. On every `fyrd` restart, the startup `AutoDeploySweep` ran `DeployGate` again for each open held deploy ask and sent `KindAutoDeploy` again, appending another `"Not auto-approved …"` line to the thread on every restart (and another `"Another Fyr deploy runs …"` line when a restart happened while another deploy or probation was active).

(2) **Persisted in kv (`engine.deploySeen`).** `Engine.deploySeen` is stored in the host key-value table under `engine.deploySeen` as a JSON map of `<threadID>/<decisionID>` to `"held"` or `"wait"`.
- `deployApproving` is never persisted: an approval closes its ask in `KindAutoDeploy`; if `fyrd` stops before the reduce commits, the ask remains open and is retried on the next start.
- **Expiry / pruning.** An entry lives only as long as its deploy ask stays open in `Thread.Decisions`. `Load` drops any persisted entry whose thread or deploy ask is gone (and updates `engine.deploySeen` when pruned); every save prunes closed asks as well, clearing `engine.deploySeen` when none remain.
- **New asks and state transitions.** A new deploy ask gets a new decision ID and is gated normally. A persisted `"wait"` entry suppresses duplicate wait lines while another deploy or probation is still busy across the restart, and still runs the gate once the deployer goes idle.

Tests: `internal/engine/autodeploy_test.go` (`TestDeploySeenSurvivesRestart`, `TestAutoDeployByTheSetting`).
