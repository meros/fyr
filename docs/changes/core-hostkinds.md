# V0.core-hostkinds: the host commands, the row's PR and the approval judge's prompt leave core for subpackages that import it

→ Amends no rule: a move, with no change in behaviour or in any JSON on the wire.

Why: core is one aggregate. `Thread` embeds every subdomain's type, `ReduceIn` calls into every subdomain, and attention and claims call each other, so a full split would make import cycles. Some of what lives in core is not part of that aggregate: core never reads it, only the engine and the fronts do. That part moves out, so core stops growing with code it does not need and a reader of core sees only what reduces its records.

1. **`internal/core/hostkinds`**: the owner's host commands, which change no record of the state, only the host's own setup through their effects: the provider registry (`provider.*`), `host.deployNow`, `host.updateNow`, `host.setupFix`, the host order (V0.132) and the host marks with `host.setupRun` (V0.171, V0.208). Their kind names, effect kinds and the host mark helpers move with them. The package registers its kinds with `core.RegisterKind` in its `init`; the engine imports it for the effects it runs, so every binary and test that builds an engine has them. These kinds add no step to core's post-reduce pipeline.
2. **`internal/core/rowpr`**: the PR a thread's inbox row shows (V0.threads-row-pr), `rowpr.Of` and `rowpr.Text`, read by the agent's `threads` tool.
3. **`internal/core/approval`**: the tool approval judge's system prompt, the context it reads (`approval.Context`), its user prompt and the parse of its answer (V0.tool-approval-judge). The event type `decision.autoApproved` stays in core with the other event types.
4. **What stays in core.** `thread.cancelMessage` and `thread.handedIn` change a thread: the handover clones a thread and its view with core's own helpers. The thread invariants and the record migrations call many unexported checks. `tracks.go` no longer exists, and no other "now" or summary projection is left that core does not read itself.
5. **One new export**: `core.MapArgs`, the map args of an Input, for kinds registered outside core. It wraps `mapArgs`; the in-core callers keep the short name, so this move touches none of the reducers that other changes reshape.
6. **Proof**: `go list -deps ./internal/core` lists no `internal/core/…` subpackage; each subpackage lists `internal/core`.
