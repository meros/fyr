# 0054 Workspaces and Stacks: multi-project working rooms, enforced cross-repo dependencies, and local integration

Date: 2026-12-28 · Status: accepted; nothing built · Spec: 3.13, 3.18, 3.19, 5.1, 13.6b, U26 · Builds on 0017 (a project is one folder), 0019 (worktree per change), 0024 (changes v2), 0031 (client names the host), 0034 (linked projects), 0046 (provider policy and fallback), 0047 (project groups), 0049 (orthogonal UX), 0050 (goals, rules and rounds), 0053 (core/forge seam) · Learns from 0044 (withdrawn)

## Context

Fyr's single-project, single-thread model (`0017` Project = one folder, `SPEC 3.4` Thread = one folder) works cleanly for isolated single-repository tasks, but breaks down on coupled multi-repo systems (for example `acme-wm` + `acme-bar` + `acme-host-config`):

1. **The scratch-folder escape hatch.** Cross-repo threads start in a scratch folder or home directory, receiving zero project playbooks or lessons and burning startup turns rediscovering repository paths.
2. **Worktree and change collisions.** `change_open` defaults `key = branch` (colliding across repos in one thread), and `gitwt.MakeWorktree` silently returns an existing worktree directory if two parallel efforts choose the same branch name (`internal/gitwt/worktree.go`).
3. **Goals (`0050`, `SPEC 3.19`) are single-project, lead-mandatory, and checklist-rigid.** Goals carry no `projects[]`, require a mandatory `Lead` (the composer can only talk to the Lead), push for PR-closed points (clashing with iterative local-build testing), and `stop.ask` nags coordinators and local-fix workers holding unpushed commits.
4. **No cross-repo local integration ("try the full workspace").** There is no clean way to assemble two `acme-wm` branches and one `acme-bar` branch into one local build on `host-a` without polluting `git.observe` / `NothingOpen` with throwaway branches or losing track of which assembled build is currently live.
5. **No enforced cross-repo landing order or cross-thread release watch.** `Change.After` is single-thread and decorative (`ChangeReady`, `mergeGate`, `prGuard`, and `Merge all ready` ignore it), and cross-thread `watch` does not exist for staged landings (`acme-wm` → `acme-bar` → `acme-host-config`).
6. **Filter and inbox blindness.** Filtering by `acme-wm` hides sibling `acme-bar` and cross-project Lead threads; `activeFilters` drops project chips when only a cross-project Lead is running.

## Options

1. **Keep Goals single-project and coordinate across repos manually or through a standing workspace mode.** A standing `acme-wm + acme-bar` workspace degenerates into the unbounded thread junk drawer that led to withdrawing Keeper (`0044`) and fights parallel efforts for one-workspace-per-thread ownership.
2. **Add a mutable shared brief, N-project playbook injection, symlinked workspace directories, and cross-thread reducer queries.** Mutable workspace prose drifts and busts LLM prompt caching (`SPEC 3.18`); injecting N full playbooks adds thousands of fixed tokens per turn; symlinks break `git rev-parse`, `allowedPRDir`, git observer path matching, and hermetic builds; cross-thread `Claims(t)` / `When.eval(t)` breaks Fyr's pure single-thread reducer invariant (`SPEC 5.1`).
3. **Separate focused multi-project Workspaces (evolving Goals) from optional Settings-only Stacks, keeping core pure via host-projected facts and ephemeral detached assembly.** Workspaces remain closable, one-effort rooms; Stacks hold only reusable multi-repo composition and owner-approved local integration commands.

### Ideas explicitly rejected

| Rejected idea | Why it was cut |
|---|---|
| `mode: focused \| standing` on Workspace | Smuggles two incompatible concepts into one record; a standing workspace becomes an unbounded junk drawer (`0044`) and conflicts with one-workspace-per-thread ownership. |
| `Workspace.Brief` (2k-char mutable prose) | Repeats stale-prose drift (`0017`, `0044`), risks silent LWW clobbering, and invalidates LLM prompt caches (`SPEC 3.18`). Replaced by a static ~60-token Project Directory plus on-demand `workspace {}` manifest. |
| N-project full playbook injection | Adds 3,000–6,000 fixed tokens per turn (`SPEC 3.18`). Existing `project_learn {project}` loads sibling playbooks on demand. |
| Symlinked workspace folders & `WORKSPACE.md` | Breaks `git rev-parse`, `allowedPRDir`, git observer path matching, and hermetic builds / Nix flakes. |
| Implicit cross-thread `Claims(t)` / `When.eval(t)` | Breaks Fyr's pure single-thread reducer invariant (`SPEC 5.1`). Replaced by host-projected `CondAfter`, persisted `t.DepLanded`, and a single `stopAskAfter` guard via `p.env.Workspace`. |
| `"Combine into 1 PR"` in `Ship local changes…` | Local combined worktrees remain unsweepable in `SweepWorktrees` (`worktreeSafe` requires remote reachability), break `NothingOpen`, and orphan `Deps` and `Points`. Replaced by clean per-branch selective shipping. |
| Dual-mode bottom composer & 10-section Workspace page | Accidental-send hazard, heavy fact duplication (`INFORMATION.md`), 390 px phone overflow, and `SPEC U26` input-unmount hazard. Replaced by 3 orthogonal tabs (`Overview \| Changes \| Details`) and a single-purpose Lead composer (or `[+ New thread]` footer when owner-led). |
| Auto-clearing `ws.Lead` on `thread.settle` | Non-atomic; breaks `thread.unsettle` Undo, corrupts `Close → Undo`, and causes mid-keystroke composer split-brain. `ws.Lead` clears only on explicit `Step down as lead`, removal, or deletion/archiving. |
| `Stack.DefaultOrder`, `Stack.LiveSlot`, `Stack.Lessons` | Redundant: `Stack.Projects` is already ordered; `HostLiveSlot` keys automatically by `Stack.ID`; a second playbook engine is unnecessary complexity. |

## Decision

Option 3. Multi-repo work splits into two orthogonal layers:

- **Workspace (evolves and replaces `Goal` in core and UI):** one focused, closable working room spanning **1 or more Projects** on a host. It holds member Threads (0 or more), observed Changes across projects, an **optional `Lead`** (supporting both owner-led and agent-led work), an **optional `Done when` checklist** (supporting both iterative local work and structured releases), **enforced cross-repo `Deps`**, and owner `Rules` (`settle`, `restart`, `hold`). Multiple Workspaces can run in parallel on the same set of projects without becoming a junk drawer.
- **Stack (optional, Settings-only — 5 fields, zero Inbox rows):** a reusable multi-repo composition holding only what persists *across* workspaces: ordered `Projects[]`, owner-only `TryCmd` / `RollbackCmd`, and optional short `Notes` (≤500 chars). Like `ProjectGroup` (`0047`), a Stack never appears in the inbox and is never required to start a Workspace; a 1-press `Save as stack…` action in Workspace `Details` creates one from any multi-project workspace.

```
Settings-only reuse layers (zero Inbox rows)
  ProjectGroup (0047)  ── policy: quiet, priority, settle, providers ──▶ Project (0017, 0034)
  Stack (optional)     ── composition: ordered projects, Try/Rollback ─▶ Workspace (evolves 0050 Goal)

Daily concepts (Inbox & daily use)
  Project (1 folder/repo + playbook + stages)
    ▲
  Workspace (1 focused effort across 1+ projects; enforces CondAfter)
    ├── Thread (agent worker or optional Lead)
    └── Change (branch / PR / worktree)
```

### 1. Data model and trust boundaries

#### `core.Workspace` (evolves `core.Goal` on the host)

```go
type Workspace struct {
	ID           string           `json:"id"`                     // "goal_*" wire-compatible during transition
	Title        string           `json:"title"`
	TitleBy      string           `json:"titleBy,omitempty"`      // ByOwner | ByAgent | ""
	Projects     []string         `json:"projects,omitempty"`     // ordered host project IDs (pruned on project.delete)
	StackID      string           `json:"stackId,omitempty"`      // optional Stack reference
	Lead         string           `json:"lead,omitempty"`         // optional Lead thread ID ("" = owner-led; never auto-promoted)
	Threads      []string         `json:"threads"`                // member thread IDs in join order (0+ allowed)
	Points       []WorkspacePoint `json:"points,omitempty"`       // optional "Done when" criteria (empty = iterative, never nagged)
	Removed      []WorkspacePoint `json:"removed,omitempty"`
	Deps         []WorkspaceDep   `json:"deps,omitempty"`         // enforced cross-thread/cross-repo dependencies
	Rules        WorkspaceRules   `json:"rules,omitzero"`         // settle, restart, hold
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	FinishedAt   *time.Time       `json:"finishedAt,omitempty"`   // closedAt in UI; kept as "finishedAt" on wire/store
	NotYet       string           `json:"notYet,omitempty"`
	UnlinkedTold *time.Time       `json:"unlinkedTold,omitempty"`
}

// ChangeRef uniquely addresses a change inside a workspace (never bare ChangeID, which hashes key alone).
type ChangeRef struct {
	Thread string `json:"thread"`
	Change string `json:"change"`
}

// WorkspaceDep means From cannot merge until After reaches observed PhaseLanded.
type WorkspaceDep struct {
	From  ChangeRef `json:"from"`
	After ChangeRef `json:"after"`
}

// WorkspaceRunLink links a point to an owner-approved Run card (ActionSpec.Request == true).
// Keyed by (Thread, Action) matching core.ActionRun.
type WorkspaceRunLink struct {
	Thread   string     `json:"thread"`
	Action   string     `json:"action"` // e.g. "run-1"
	LinkedAt time.Time  `json:"linkedAt"`
	OkAt     *time.Time `json:"okAt,omitempty"` // fallback once ActionRun is trimmed/cold
	Off      bool       `json:"off,omitempty"`
}
```

#### `core.Stack` and `HostLiveSlot` (strictly owner-only)

```go
type StackProject struct {
	ProjectID string `json:"projectId"`
	// EnvSlug is a stable, unique shell-safe identifier (^[A-Z][A-Z0-9_]*$, e.g. "ACME_WM", "ACME_BAR"),
	// auto-suggested at creation and immune to project renames or separator collisions.
	EnvSlug   string `json:"envSlug"`
}

type Stack struct {
	ID              string         `json:"id"` // "stk_<16 hex>"
	Name            string         `json:"name"`
	Projects        []StackProject `json:"projects"`                  // ordered: canonical stack & default ship order
	TryCmd          string         `json:"tryCmd,omitempty"`          // shell cmd receiving FYR_WS_DIR_<SLUG>, FYR_WS_CACHE_DIR, FYR_WS_MANIFEST
	TryAllowed      bool           `json:"tryAllowed,omitempty"`      // reset to false on ANY edit to TryCmd
	RollbackCmd     string         `json:"rollbackCmd,omitempty"`
	RollbackAllowed bool           `json:"rollbackAllowed,omitempty"` // reset to false on ANY edit to RollbackCmd
	Notes           string         `json:"notes,omitempty"`           // optional static owner note (<=500 chars)
	UpdatedAt       time.Time      `json:"updatedAt"`
}

// HostLiveSlot is keyed automatically by Stack.ID (zero user configuration).
type HostLiveSlot struct {
	StackID     string            `json:"stackId"`
	WorkspaceID string            `json:"workspaceId"`
	Heads       map[string]string `json:"heads"` // projectID -> assembled commit SHA
	At          time.Time         `json:"at"`
}
```

**Security invariants on `Stack`:**

- `stack.create`, `stack.update`, and `stack.delete` are strictly `ownerOnly`. No agent MCP tool may create or mutate a Stack, and `ownerAsked` auto-approval is explicitly forbidden on Stack commands.
- Any edit to `TryCmd` resets `TryAllowed = false` in `ReduceStack`; any edit to `RollbackCmd` resets `RollbackAllowed = false`.
- Assembled paths and workspace metadata are passed exclusively via `exec.Cmd.Env` (`FYR_WS_DIR_<EnvSlug>`, `FYR_WS_CACHE_DIR`, `FYR_WS_MANIFEST`, `FYR_WS_ID`, `FYR_WS_TITLE`) and are never string-substituted into shell command text.

### 2. Pure single-thread core invariants and engine hygiene

1. **Empty `Threads` and optional `Lead`:**
   - `loadWorkspaces` preserves open workspaces with `len(Threads) == 0`; moving the last thread out of a workspace succeeds cleanly.
   - `Lead == ""` is a first-class owner-led state. `loadWorkspaces`, `ReduceWorkspace`, and `Reopen` never silently auto-promote `Threads[0]` to `Lead`.
   - `thread.settle` never auto-clears `ws.Lead`, preserving `thread.unsettle` Undo, `Close → Undo`, and `SPEC U26` composer stability. When the Lead is settled, the Lead composer shows a calm hint (`"Lead settled · Send wakes lead, or Step down as lead"`). `Lead` clears only on explicit `Step down as lead` (`lead: ""`), removing the Lead from the workspace, or deleting/archiving the Lead thread.
   - Owner-to-Lead member notices emit only *after* `thread.create` commits (never inside `KindGoalJoin` before start/Undo), carrying `initiator` so Lead is notified only when `initiator != ws.Lead` (coalesced under key `"workspace:members"`, non-waking while Lead is busy). Starting a Lead mid-flight on an owner-led workspace seeds its first message with the live Workspace Manifest and sends a non-waking notice to existing members.
2. **Zero-point and zero-thread semantics:**
   - `ViewWorkspace.Ready` and close offers fire only when `len(ws.Points) > 0 && v.Done == len(ws.Points) && !openWork`. Iterative 0-point workspaces are never nagged to close (`WorkspaceUnlinked` skips them; `goalDoneText` returns `""`, never `"No list yet"`).
   - A 0-thread open workspace sits in `Moving without you` (`waiting: "No threads yet"`), never in `Finished` with a checkmark.
   - An open workspace whose workers are idle with unpushed local branches labels itself honestly (`"3 local branches"` or `"Ready to try"`), never false-done.
3. **Observed non-PR point proofs (`WorkspaceRunLink`):**
   - Restricted to owner-approved Run cards (`ActionSpec.Request == true`), keyed by `(Thread, Action)` matching `core.ActionRun`.
   - Live-checks `lastRunOf(th.T.Runs, l.Action, OnThread)` first, falling back to `OkAt` only once the Run record is trimmed/cold. If a Run card is re-run and fails, `OkAt` clears and the point re-opens.
   - Derives `PointYours` while awaiting approval, `PointMoving` while running, and `PointDone` only when all non-`Off` linked Runs (at least one) are OK and no other linked work is open.
   - A replacement Run card linked by the same thread on the same point supersedes an earlier failed Run link; the point row shows the Run card's `why` and command inline.
4. **Standstill pushes (`hold` rule) for owner-led workspaces:**
   - `Front` gains a dedicated `sendWorkspaceStill(host, hostID, ws)` path when `g.Still == ""` or `l.raw[g.Still] == nil`, evaluating workspace-wide quiet hours across `ws.Projects` and deep-linking straight to `/?ws=<hostId>/<wsId>`.
5. **Multi-project quiet hours, priority, and deletion (`0047`):**
   - A workspace is quiet only when *every* project in `ws.Projects` (and every open member thread) is quiet.
   - Workspace priority is the maximum across `ws.Projects` (`high > normal > low`).
   - `project.delete` atomically prunes the deleted project ID from `ws.Projects` and `Stack.Projects`.
6. **Cache-friendly agent context (`SPEC 3.18`) and on-demand manifest:**
   - `Engine.ProjectPrompt` injects a static ~60-token Project Directory that changes only when `ws.Projects` changes (plus optional static `Stack.Notes`, ≤500 chars):
     ```
     Workspace "acme-wm + acme-bar: protocol v1" spans:
     - acme-wm (p_1): /srv/acme/acme-wm (this thread's folder)
     - acme-bar (p_2): /srv/acme/acme-bar
     - acme-host-config (p_3): /srv/acme/acme-host-config
     Call workspace {} for live threads, branches, worktree paths, SHAs, and PRs.
     Call project_learn {project: "<name>"} for another project's playbook, and thread_new {project: "<name>", ...} to start work there.
     ```
   - When starting a Workspace with an initial prompt, Lead defaults to `ws.Projects[0]` (overridable in `More → Folder`), inheriting real repo instructions and provider policy without an extra scratch session.
   - Calling `workspace {}` returns a structured live manifest of host-observed facts: projects, member threads (`id`, `title`, `project`, `state`, `lead`), every change across all projects (`changeRef`, `project`, `repo`, `branch`, `worktreePath`, `headSha`, `ahead`, `dirty`, `phase`, `prUrl`, `checks`, `after[]`), live slot status (with stale commit count), and points.
7. **Multi-repo engine fixes:**
   - **`gitwt.MakeWorktree` collision guard:** namespace workspace worktrees as `<repo>/.claude/worktrees/<ws-short>-<branch-slug>` and refuse to silently return an existing worktree owned by another active thread or workspace.
   - **`change_open` multi-repo keys:** accept `project` (name or ID) alongside `repo`; default `Key` to `<repoBase>:<branch>` whenever `repo` or `project` is set or the thread already tracks a change in another repo; document `worktree: true` as canonical (keeping `workspace: true` as a silent alias).
   - **`thread_new {project}`:** resolve `cwd` from `Project.Folder`, enforce the target project's `ProviderPolicy` (`0046`), inject the target playbook plus Workspace Directory, and join the workspace automatically.
   - **`e.projectForChange(t, c)`:** resolve project by matching `c.Worktree.Path`/`c.Repo` first, falling back to `t.ProjectID`, fixing stage probes (`probeJobsOf`), `stageMoments`, and `then: "<stage>"` for multi-repo threads.
   - **`stopAskAfter` guard:** using `p.env.Workspace` in `afterPass`, skip `stop.ask` when `t` is the Lead of an open workspace with member threads, or when `t` is a member whose last message came from the Lead and `t` holds unpushed local commits. Workers waiting for workspace test or ship use `thread_hold`.

### 3. Enforced cross-repo `Deps` (`CondAfter`) and pure cross-thread `watch`

Fyr's single-thread reducer invariant (`SPEC 5.1`) and `0053`'s forge seam remain strictly intact — `Claims(t)` and `When.eval(t)` never read other threads:

1. **Canonical `WorkspaceDep` with cycle validation:** `ReduceWorkspace` validates acyclicity across `Deps` (`From`/`After` stored as `ChangeRef{Thread, Change}`, resolved from `project:branch` or `owner/repo#N` at tool call time).
2. **Aggregate transitive host projection (`workspacesMoved`):**
   - Groups all `Deps` by `From`, walking transitively (`A → B → C`) so fan-in and multi-hop chains never overwrite one another.
   - Evaluates upstream landing using Fyr's observed-landing predicate (`c.Phase.Reached(PhaseLanded) && (c.PhaseBy != ByAgent || c.ForgeMerged())`).
   - Projects a single `CondAfter` condition onto `From`'s change using existing `CondStatus` values only:
     - Any upstream `PhaseAbandoned`, `PhaseReverted`, closed unmerged, or missing → `CondFail` (e.g., `"Upstream acme-wm #108 was closed/reverted"`).
     - Else any upstream not yet landed → `CondPending` (e.g., `"Waiting for acme-wm #108"`).
     - Else all upstreams landed → `CondOK`.
   - When a thread leaves a workspace, is deleted, or the workspace closes, `Follow` clears `CondAfter` so no change is ever stranded unmergeable.
3. **Enforced in all three merge gates:**
   - **`ChangeReady(c, running)`:** returns `""` when `CondAfter` is `CondPending` or `CondFail` (gating `Merge all ready` and auto-merge).
   - **`mergeGate()`:** `CondPending` returns `gateWait` (pulling even an already-visible Merge Ask out of `t.Decisions` back into `t.HeldAsks` until `CondOK`); `CondFail` returns `gateClose`.
   - **`prGuard(merge=true)`:** refuses manual PR-tab `Merge` and `action.run` when `CondAfter` is `CondPending` or `CondFail`.
4. **Pure cross-thread `watch {kind: "changeLanded", change}`:**
   - `workspacesMoved` scans both `ws.Deps` and active sibling `watch {kind: "changeLanded"}` rules, allowing a downstream thread (such as `acme-bar`) to arm a watch *before* opening its own branch.
   - **Squash-merge SHA safe:** for forge PRs (`c.HasForgeItem()`), waits until `c.PR.Merged() && c.PR.MergeSHA != ""` and delivers `c.PR.MergeSHA`, falling back to `RecordHead(c)` only for non-forge git merges.
   - **Zero missed-watch race:** observed landings persist into `t.DepLanded[ref]` so `WhenDepLanded` evaluates purely against `t`'s own state. If the upstream change has already landed when `watch` is armed, the tool returns the landing fact and `mergeSha` immediately.

### 4. Ephemeral `_try-*` assembly, `FYR_WS_CACHE_DIR`, `HostLiveSlot`, and selective `Ship`

Local multi-repo integration lets the owner test one or more branches per repository together on `host-a` without disturbing agent worktrees, build caches, or `NothingOpen`:

1. **Detached ephemeral worktree (`<repo>/.claude/worktrees/_try-<ws-short>`):**
   - Always assembles into `_try-<ws-short>` on a detached `HEAD`, even for a single branch, never mutating or locking an agent's active worktree (avoiding build-tool lock races and accidental `CondClean` dirtiness).
   - **Dirty-file honesty:** if a single branch has uncommitted edits, warn explicitly (`"acme-wm (fix-focus) has uncommitted files not in HEAD"`) with 1-tap `Ask thread to commit` (or explicit confirm to build `HEAD`). If 2 or more branches in one repo are being merged and any is dirty, block assembly upfront with 1-tap `Ask thread to commit`.
   - **Clean git assembly:** run `exclude(common)` so `.claude/worktrees/_try-*` never dirties main repo `git status`; clear prior state (`git merge --abort`, `git reset --hard`, `git clean -fd`) before `git checkout --detach origin/<base>`; merge branches sequentially (`git -c user.name=Fyr -c user.email=fyr@local merge --no-edit <sha>`, never octopus merge). On conflict, abort cleanly (`git merge --abort`, `git reset --hard`) and report `(branchA, branchB, conflictedFiles[])`.
   - **Hermetic & incremental build cache harmony:** `_try-<ws-short>` stays a clean source tree (safe for Nix `path:` and `git+file:` without copying multi-GB build directories into `/nix/store`). Fyr exports `FYR_WS_CACHE_DIR` (`~/.cache/fyr/ws/<ws-short>/`) *outside* the worktree so `TryCmd` can point incremental build caches (such as `CARGO_TARGET_DIR="$FYR_WS_CACHE_DIR/cargo"`) there across iterations.
   - **Sweep and observer isolation:** `SweepWorktrees()` and `git.observe` explicitly skip `_try-*` paths (no synthetic Change cards, no Leftovers clutter, no `refs/fyr/worktrees/` pins). The workspace engine force-removes `_try-<ws-short>` and cleans `FYR_WS_CACHE_DIR` on Workspace `Close` and `Delete`, backed by an orphan GC pass that respects active `Cwds`.
2. **Execution and `HostLiveSlot`:**
   - Owner-clicked `Try` in the UI executes immediately when `Stack.TryAllowed == true` as a workspace-scoped host action (working even with `Lead == ""` and 0 threads), showing inline progress and expandable output.
   - Agent-called `workspace_try` opens a standard owner-approved Run card showing the exact `TryCmd` and resolved `FYR_WS_DIR_*` paths.
   - `TryCmd` starts in the first project's `_try-<ws-short>` when it has one, else in its normal folder; `RollbackCmd` always starts in the normal folder, since `_try-*` may be gone (V0.try-starts-in-copy; this record first left it open).
   - On exit 0, the host records `HostLiveSlot{StackID, WorkspaceID, Heads, At}`, surfacing `Live on host-a` (or `Live on host-a · 2 new commits` when any member branch advances).
   - Closing the workspace currently holding `HostLiveSlot` warns explicitly and offers `Also roll back host-a` when `RollbackCmd` is configured and allowed.
3. **Selective `Ship local changes…`:**
   - On the `Changes` tab (whenever ≥1 workspace branch has unpushed commits, with or without an existing PR), opens a sheet with per-branch checkboxes: unpushed with no PR (`"Push & open PR"`), unpushed commits on an existing PR (`"Push N new commits to PR #42"`), and running or dirty branches disabled/flagged (`"Still working"` or `"Uncommitted edits · Ask to commit"`).
   - Includes one toggle (`Merge in stack order`, pre-filled from `Stack.Projects` and editable) and one submit button (`Ship N branches`) that resumes held worker threads, sends each an owner instruction to push / open PR / request merge, and records the corresponding `WorkspaceDep`s when ordered.

### 5. Rolling-upgrade compatibility and naming hygiene (`0031`, `0034`)

- **UI noun:** `Workspace` replaces `Goal` across desktop and phone (`web/src/` already labels git worktrees `"Worktree"`).
- **Internal and MCP hygiene:** rename Go struct `core.Workspace` → `core.Worktree` (keeping JSON tag `"workspace,omitempty"` on `Change`); document `worktree: true` on `change_open` while keeping `workspace: true` as a silent alias; expose MCP tool `workspace` while keeping `goal` as a silent alias.
- **Mixed-version rolling upgrades (new host ↔ old front/web and old host ↔ new front/web):**
  - Keep SSE `FrameGoals` (`"goals"`), `/state`'s `"goals"` key, `"finishedAt"` wire/store JSON key (preventing Go `encoding/json` from reopening finished goals on upgrade), and `goal_*` IDs / `goal.*` commands during the transition window, gated by host capability flag `capabilities.workspaces: true` in `/state` so new clients invoke multi-project/owner-led/deps commands only on upgraded hosts.
  - Deep links remain host-qualified per `0031`: `?ws=<hostId>/<id>`, with `?goal=<hostId>/<id>` redirecting seamlessly.
  - Update `web/src/api/hostfeed.ts:stampGoals` to stamp all new host-local references (`projects[]`, `stackId`, `deps[].from.thread`, `deps[].after.thread`, `points[].runs[].thread`) and update `web/src/api/http.ts` for reply stamping.

### 6. Phone-first, orthogonal 3-tab UX (`INFORMATION.md`, `0049`, `SPEC U26`)

Desktop and phone stay in sync through shared components:

- **Inbox toggle and `WorkspaceRow`:**
  - `Grouped | All threads` toggle shown only when ≥1 open workspace exists.
  - 360 px / 390 px-safe uniform 3-line `WorkspaceRow` (subject-first per `INFORMATION.md`):
    - Row 1: single fixed-width `[StateIcon]`, full-width workspace title, `[Age]`.
    - Row 2: subject first plus compact counts (`"Style acme-wm labels · 1 choice, 2 to merge"`).
    - Row 3: thin `GoalBar` + `4/6` (plus `Live on host-a` when live) if points exist; otherwise quiet single-line metadata (`"acme-wm · acme-bar · Live on host-a"` or `"acme-wm · acme-bar · 2 ready to merge"`, plain words).
- **Link-aware `ScopeFilterBar` (`0034`):**
  - `activeFilters` marks a project active if any in-view thread *or* any open workspace's `ws.Projects` (matched via `Link`) includes it.
  - Filtering by `acme-wm` shows workspaces containing `acme-wm` in `Grouped`, and `acme-wm` threads plus cross-project Lead threads of `acme-wm` workspaces in `All threads`.
  - `ChangesBoard` gains a Workspace filter in `ScopeFilterBar`.
- **Workspace page (`?ws=<hostId>/<id>`, 3 orthogonal tabs, U26-safe):**
  - Header: single-line non-wrapping kicker (`acme-wm · acme-bar · Live on host-a · ⋯ · ×`), title (1–2 lines), optional `GoalBar` (only when `points > 0`), and fixed-height status strip (subject first + `Try` + one specific primary CTA: `[Answer]` / `[Merge]` / `[Run]` / `[Approve]` when 1 card waits, or `[Round N]` when ≥2 wait to launch a workspace-scoped Round).
  - One `SegmentedControl`: **`Overview | Changes (N) | Details`** (with a subtle indicator on `Details` when rules are enabled).
  - **`Overview` tab:** fixed-height `Lead says` block (only if `Lead != ""`), `Done when` (only if `points > 0`; add first point via `⋯`), `Threads` in `useStill` order (`[+ New thread]`, `[Add…]`, waiting threads at top with inline `NeedButton`, Lead `⋯` menu `Step down / Settle / Remove`, worker `⋯` menu `Make lead / Remove`, collapsed settled count), and collapsed `Since you last looked` disclosure (including recent rule acts with Undo). On a 390×844 phone, `Threads`, the top waiting action, `Try`, and `Live on host-a` remain above the fold.
  - **Bottom footer (single-purpose, U26-safe):** when `Lead != ""`, a single-purpose Lead composer (never dual-mode; shows a calm hint if Lead is settled). When owner-led (`Lead == ""`), a clean 48 px footer with `[+ New thread]` and `[Start lead…]`.
  - **Workspace-scoped `NewThreadFormView`:** `[+ New thread]` opens the flat `NewThreadFormView` (full Model / Effort / Attachments / Skills / Quota parity) with 1-tap workspace project pills at the top (`[acme-wm] [acme-bar] [acme-host-config]`, last-used pre-selected). `[Start lead…]` opens the same form pre-bound as Lead (default folder `ws.Projects[0]`).
  - **`Changes (N)` tab:** reuses `0049` `ChangeCard` grouped by project, showing local branches, PRs, enforced `Waiting for acme-wm #108` badges, `Try` / `Rollback` / live output, `Ship local changes…`, and dependency-gated `Merge all ready`.
  - **`Details` tab:** `Projects` (add/remove, 1-press `Save as stack…` when ≥2 projects and no stack, edit stack link), `Rules` (`settle`, `restart`, `hold`), and `Without you` undoable act log.
- **Flat `NewThreadFormView` (`0049` Pillar 5.2):**
  - Phone header: `New` + `SegmentedControl` `Thread | Workspace` + `×` (~280 px, fits 360 px phones), with 1-line finishability framing (`"For one focused effort — close when done. Save reusable repo sets as a Stack."`).
  - Host-first (`V0.139`) on multi-host setups, single `Favorites` strip (learning both thread and multi-project workspace combinations), single `Projects` multi-select picker with saved Stacks at the top, and one primary submit button (`Create workspace` when prompt is empty, `Start workspace` when filled).

### 7. Phased delivery (5 independent PR slices)

Each phase lands independently with green `make test` and its own `docs/changes/` entry:

| Phase | Slice | Scope |
|---|---|---|
| **1** | **Multi-Repo Engine Hygiene** | `gitwt.MakeWorktree` collision guard; `change_open` key default (`<repoBase>:<branch>`, `project`, `worktree` alias); `thread_new {project}`; `e.projectForChange` for probes/moments/`thenStage`; `stopAskAfter` guard via `p.env.Workspace`. |
| **2** | **Workspace Core & Wire-Compatible Evolution of Goal** | Extend `core.Goal` → `Workspace` (`Projects[]`, optional `Lead` without auto-promotion or settle-clearing, optional `Points`, `WorkspaceRunLink` keyed by `(Thread, Action)`), static Project Directory, live `workspace {}` manifest, post-commit Lead notices, host-qualified `?ws=<host>/<id>`, `capabilities.workspaces` guard, `sendWorkspaceStill`, `stampGoals` ref stamping. |
| **3** | **Phone-First Workspace UX** | 3-tab Workspace page (`Overview \| Changes \| Details`), flat `New → Workspace` multi-project picker + 1-tap pills on `+ New thread`, `Grouped \| All threads`, 360 px subject-first row, Link-aware `ScopeFilterBar`, workspace-scoped Round, Lead `⋯` controls, 0-thread and 0-point fixes in `goals.ts`. |
| **4** | **Enforced Cross-Repo `Deps` & Pure `watch`** | `WorkspaceDep` + transitive aggregate `CondAfter` projection enforced across `ChangeReady`, `mergeGate`, and `prGuard(merge=true)` + pure `watch {kind: "changeLanded"}` (scanning `Deps` and sibling watches, squash-safe `PR.MergeSHA`, persisted `t.DepLanded` with arm-time check). |
| **5** | **Stacks, Ephemeral `Try` Assembly & `Ship`** | Owner-only `core.Stack` (5 fields, `EnvSlug`, `Save as stack…`), detached `_try-<ws-short>` sequential merge assembly, `SweepWorktrees`/`git.observe` isolation, `FYR_WS_CACHE_DIR`, `HostLiveSlot` (`Live on <host>` + Close rollback warning), and selective per-branch `Ship local changes…`. |

## Consequences

- `0017` and `0034` remain intact: a Project is still one folder per host (optionally linked across hosts), a Workspace is a closable multi-project working room, and a Stack is an optional Settings-only composition layer with zero inbox footprint.
- Fyr's pure single-thread reducer invariant (`SPEC 5.1`) and `0053`'s core/forge adapter seam remain intact: cross-thread dependencies and landings are projected by the host into `CondAfter` and `t.DepLanded` rather than read across threads inside `Claims` or `When.eval`.
- Rolling upgrades across mixed-version hosts and fronts preserve existing Goal records, finished states, and deep links without downtime or data loss.
- Local multi-repo builds never mutate agent worktrees, pollute `git status` or `NothingOpen`, or copy multi-GB build artifacts into hermetic build stores, and every Stack command stays strictly under explicit owner approval.
