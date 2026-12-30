# V0.workspace-stacks-ui: frontend Stacks Settings UI, `Save as stack…`, `Try`/`Live on <host>`/`Rollback`, selective `Ship` sheet, and `CondAfter` dependency badges

*Amended by V0.stack-explains-itself: the folder names (`EnvSlug`) are folded below the commands, and the screens say what a stack is for.*

Implements Phase 5b (frontend) of decision 0054 (`docs/decisions/0054-workspaces-and-stacks.md`) across desktop and phone in sync (`SPEC 13.6b`, `13.8`, `U26`).

**Situations addressed (`docs/INFORMATION.md`):**
- *Triage the inbox:* Inbox `WorkspaceRow` Row 3 surfaces live integration state using the friendly host name (`acme-wm · acme-bar · Live on host-a`, or `Live on host-a · 2 new commits` when `movedBranches > 0`, never hardcoded `"laptop"`, Rule 3), alongside `GoalBar` + `4/6` when checklist points exist.
- *How far is the goal? / Something is wrong:*
  - Workspace `.glh` kicker displays projects plus live status on one non-wrapping ellipsized line (`acme-wm · acme-bar · Live on host-a` or `acme-wm · acme-bar · Live · 2 new`, U26 safe).
  - Workspace `.gh-s` bar and `Changes (N)` tab expose 1-tap `Try` / `Try · N new` and `Rollback` when allowed on the attached Stack, streaming live status, folding finished `TryRun` output into one summary line behind a `Disclosure` (Rule 7), and showing inline U26-safe dirty/conflict callouts with 1-tap `Ask thread to commit` + `Build HEAD anyway` (single-branch dirty) or exact branch/file conflict details (never stealing focus).
  - Closing a workspace that currently holds `HostLiveSlot` warns explicitly (`"This workspace is currently live on host-a."`) and offers an `Also roll back host-a` checkbox when `RollbackCmd` is allowed.
- *Approve a merge / Ship local changes:*
  - `ChangeCard` renders host-projected `CondAfter` conditions as dedicated dependency badges (`Waiting for acme-wm #108` in neutral pending tone, or `Upstream acme-wm #108 was closed/reverted` in error tone, omitting raw `"after"` text per Rules 3 & 8), and `Merge all ready` / `greenMerges` exclude dependency-gated changes.
  - Selective per-branch **Ship local changes…** `Overlay` (modal on desktop, bottom sheet on phone; never `"Combine into 1 PR"`) classifies each local unpushed branch (`"Push & open PR"`, `"Push N new commits to PR #42"`, disabled `"Still working"` for running threads, disabled `"Uncommitted edits"` + 1-tap `Ask to commit` for dirty worktrees) with a `Merge in stack order (<p1> → <p2>)` toggle and single `Ship N branches` submit calling `workspace.ship`.
- *Configure reusable multi-repo stacks (Settings-only, zero Inbox presence):*
  - `Settings → Projects` gains a compact host-scoped **Stacks** card alongside `Groups`, with `+ New stack` and a `projects/stack/<id>` editor for ordered `Projects` (canonical build & default ship order) with validated `EnvSlug` (`^[A-Z][A-Z0-9_]*$`, previewing `FYR_WS_DIR_<SLUG>`), `TryCmd` + `Allow try command` switch and `RollbackCmd` + `Allow rollback command` switch (reset automatically on edit with warning), optional `Notes` (≤500 chars), and danger-confirmed `Delete stack`.
  - Workspace `Details` tab and `⋯` menu offer 1-press `Save as stack…` when a workspace has ≥2 projects and no `stackId`, pre-filling `ws.Projects` and auto-suggested `EnvSlug`s.
  - `New → Workspace` lists saved host Stacks at the top of the `Projects` picker so picking a Stack populates `stackId` and ordered `projects` in 1 tap.
- *SSE & store wiring:* Subscribes to `stacks` and `liveSlots` SSE frames, decodes and preserves object identity in `store.ts` (including host-id rotation), and exercises all flows in `?mock=rail&goals=big`, unit tests (`web/test/workspace-stacks.test.ts`), and Playwright E2E (`web/test/layout.e2e.mjs` across `1280×800`, `390×844`, and `360×740`).
