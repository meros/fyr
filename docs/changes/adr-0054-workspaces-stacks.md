# V0.adr-0054-workspaces-stacks: decision record 0054 for multi-project Workspaces and optional owner-only Stacks

→ decision record only (`docs/decisions/0054-workspaces-and-stacks.md`). No rule change.

Records the architecture for evolving single-project Goals (`0050`) into closable multi-project Workspaces and optional Settings-only Stacks across five phased PR slices:

1. Multi-repo engine hygiene (`gitwt.MakeWorktree` isolation, `change_open` `<repoBase>:<branch>` keys and `worktree` alias, `thread_new {project}`, `projectForChange`, `stopAskAfter` guard).
2. Wire-compatible `core.Workspace` evolution of `core.Goal` (multi-project, optional `Lead`, optional `Points`, `(Thread, Action)` `WorkspaceRunLink`, static Project Directory, `workspace {}` live manifest, `capabilities.workspaces` rolling-upgrade guard).
3. Phone-first, `SPEC U26`-safe 3-tab Workspace UX (`Overview | Changes | Details`), flat `New → Workspace`, `Grouped | All threads`, and Link-aware `ScopeFilterBar`.
4. Enforced cross-repo `WorkspaceDep` via host-projected `CondAfter` across all three merge gates plus pure cross-thread `watch {kind: "changeLanded"}` backed by `t.DepLanded`.
5. Owner-only 5-field `core.Stack`, detached `_try-*` local assembly with `FYR_WS_CACHE_DIR` and `HostLiveSlot`, and selective per-branch `Ship local changes…`.
