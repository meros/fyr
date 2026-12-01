# V0.engine-boundaries: the engine's production code links neither the testing package nor the agent manager; git and worktree helpers live in internal/gitwt

→ V0.structure-cost (4), V0.change-worktree, decision 0039 (V0.trans-host-handover), #35. No behaviour change.

(1) **No `testing` in the daemon.** The engine chose whether every apply runs the serialization check with `testing.Testing()`, which linked the testing package into `fyrd`. The switch is now the exported variable `engine.SerialCheckEveryApply`, off by default. The test mains of the packages that build engines (`engine`, `server`, `front`) turn it on, so their tests check every apply as before; the apply benchmark turns it off for its run. Other packages' tests that build an engine get the production cadence (every 64th apply, and every thread at load).

(2) **`internal/gitwt`.** The git helpers the engine borrowed from the agent package move into their own package, which both use:
- `Facts` (was `gitFacts`), the `Git` observer and `NormalizeRemote`;
- `MakeWorktree`, `WorktreeReq` and `WorktreeDir`;
- `ReadHandover` (was `readHandoverGit`) and `PrepareTargetWorktree`.

(3) **The agent types the engine used move to core.** The handover data `HandoverGit`, `HandoverInReq` and `HandoverInResult` go to `core/handover.go` (the engine's `HandIn` and its `HandoverIn` dependency take them, V0.engine-handin); `HoldEnded`, why a held heavy call's wait ended, goes to `core/heldcall.go` (V0.heavy-hold-in-call). `ApprovalContext` (the trusted context of the approval judge) goes to `core/approval.go` beside `ApprovalMessage`, and the message origins `FromView` and `FromHandover` go to `core` beside `Effect.From`.

(4) **What remains.** The engine's production code no longer imports `internal/agent`; it reaches the manager only through its interfaces (`Agents`, the title and search interfaces), which `cmd/fyrd` wires. The engine's tests still import `internal/agent`: they run a real manager against the fake CLI. `TestEngineImports` fails when the engine's production code imports `testing` or `internal/agent` again.
