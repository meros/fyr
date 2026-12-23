# 0049 Orthogonal UX: one shell, one card, one strip, one vocabulary

Date: 2026-12-17 · Status: accepted; built (Pillars 1–6) · Spec: 6.1, U1–U30 · Builds on 0006, 0011, 0015, 0024, 0031, 0047

**Context.** Fyr's design book (`design/system/README.md`) describes a calm control room for coding agents: neutral surfaces, one signal hue (`beam`), desktop and phone in sync, and no interruptions while the owner acts (SPEC U26). Over ~200 incremental `V0.*` additions, however, capabilities accumulated *beside* one another rather than *through* shared primitives. By December 2026, `web/src/` contains 280+ modules and 17 stylesheets (~6,260 lines of CSS across three competing layers) where every core concept is implemented three to five ways:

- **Routing & shells:** Desktop switches the main pane via four independent state variables (`view`, `board`, `gatedThread`, `dialog === "settings"`), traps an eight-page Settings app inside a modal with no URL sync, keeps a half-open `peek` mode, hides `theme` and `tool details` in the `?` keybar, and leaves the lighthouse logo non-interactive. Phone hides `Status`, `Changes`, and `Settings` inside a `More` sheet without attention badges, duplicates the project filter across two incompatible sheets, and breaks `projects/<id>` out of Settings into a separate screen (`MProject`). `ChangesBoard` ignores the inbox's host and project filters.
- **Inbox & host queues:** Six sections with scrambled shortcuts (`g1, g6, g3, g2, g4, g5`), a split 10 s auto-hide timer (header click vs. rail jump), two diverging row layouts, mixed `"Your move"` / `"Needs you"` vocabulary across views, two parallel heavy-job queue systems (`slot-queue` vs. `heavy-queue`) with a read-only rail hover card, and a desktop `HomeScreen` that repeats `Your move` and `HostMeters`/`Quotas` right beside the inbox and rail.
- **Thread actions & cards:** Five separate surfaces when an agent wants the owner to act (`DecisionCard`/`MAllow`, `AskCard`/`MAsk`, `DockRun`/`RunCard`, `NextSteps` inline `DockRun`, and `ChangeCard` `NeedLine`/`OfferBar`), plus four separate Merge flows with inconsistent sensitive warnings. On phone, opening a card hides the thread body behind a one-line stub and omits desktop's `+N more` indicator.
- **Strips, banners & waits:** Three global top banners plus six strips stacked under the thread header, plus `CatchUpBlock`, `Filmstrip`, `WaitsStrip`, and `AgentStatus` (which deduplicates against `WaitsStrip` by string prefix), while scheduled wakes and `settleWhenDone` (missing a Cancel button) live in `ThreadDetails`.
- **Settings & New Thread:** Per-host settings are split across four pages (`Hosts`, `Providers`, `Automation`, `Setup`) that each repeat `<HostTabs>` and cross-link back and forth. Provider-to-project/group policy is editable in three places. `ProjectEditor` has nine folded sections (up to six interactive layers to inspect a Playbook probe). `New Thread` nests an inline `ProjectList` and `NewProjectStep`, producing competing submit buttons.
- **Visual & interaction plumbing:** `web/src/ui/FyrCards.tsx` is unused in production while `warm.css` and `refresh.css` patch legacy rules with `:not(.ui-*)` exclusions, alongside five duplicated desktop-popover/phone-sheet wrappers, four disclosure patterns, and four copy implementations.

**Options.**

1. Keep patching individual screens in place. Low short-term churn, but every new feature adds another special case and widens desktop/phone drift.
2. Redesign from scratch and drop power features (multi-host tuning, playbooks, queue ordering, quiet hours, merge briefs). Simpler on paper, but breaks real daily workflows.
3. **Orthogonal KISS convergence:** collapse every duplicated UI mechanism into a small set of shared, responsive primitives across both fronts while preserving 100% of existing functionality, SPEC U26 (no-interrupt), and desktop/phone parity.

**Decision.** Option 3, structured into six orthogonal pillars and delivered in six focused, independently shippable PRs sequenced after the active `hardening/*` frontend PRs land on `main`.

---

## Non-Negotiable Invariants

Every PR under this decision obeys five rules:

1. **Zero lost functionality.** Every existing command, filter, keyboard workflow, host diagnostic, playbook probe, provider policy, quota readout, queue operation, merge brief, and quiet-hours control remains reachable — in one obvious place rather than three.
2. **Desktop and phone parity (`CLAUDE.md`).** Every route, badge, filter, card, and setting exists on both fronts through shared components. Differences are permitted only for touch target size, no keyboard, or no hover, and must be documented next to the code.
3. **Never interrupt the owner (SPEC U26).** Nothing arriving from a host, agent, or timer steals focus, unmounts or repurposes a text input, opens a modal/sheet, or shifts the row under the pointer or cursor.
4. **One vocabulary everywhere.** The primary owner-attention label is **`Your move`** across every user-facing surface (Inbox, Home/Status, Changes board, Catch-up block, JumpBar, Invariants, and rail/sheet counts). Internal API keys (`needs`, `attention.section`) remain unchanged for wire compatibility.
5. **Visual verification.** Every PR touching `web/src/` ships with before/after screenshots on both desktop (`1280×800`) and phone (`390×844`) attached to its merge brief, and passes `nix develop --command make test` (including `type-scale`, `space-scale`, `state-colors`, `lamp`, and Playwright layout tests).

---

## Pillar 1 — Shared Primitives & 3-Slot Notices

**Goal:** Eliminate ad-hoc strip, popover, disclosure, and copy plumbing, and collapse 13+ competing banners/strips/wait bars into three structured slots.

### 1.1 Four Missing Shared Primitives (`web/src/ui/`)
- **`AnchoredOverlay`**: One responsive overlay primitive rendering a positioned popover (`HoverCard` + `usePopoverDismiss`) on desktop and a portaled `BottomSheet` on phone. Replaces the five copy-pasted implementations (`DeskDetails`/`MThread`, `ThreadMeters`, `ThreadHeavyChip`, `DeployMark`, `ChangeCard` more-menu, and `MergeDialog` container switching).
- **`Disclosure`**: One accessible disclosure built on native `<button aria-expanded>` (variants: `inline | row | card`), replacing `<details class="eff-det">`, `<div role="button">` + `keyActivate`, ad-hoc `<button aria-expanded>`, and `FailureDetails`/`DetailsToggle`.
- **`CopyButton`**: One copy control built on `ui/Button` (with copied feedback and optional fallback error text), plus a `copy` prop on `CodeWell`. Replaces `CopyCmd`, `CopyButton`, inline folder copy, and ad-hoc DOM delegation where applicable.
- **`NoticeBar`**: One composable horizontal strip (`{ tone, icon, summary, meta?, actions?, expandableBody?, onDismiss?, dismissKey? }`) with a shared `useDismissedKey` hook.

### 1.2 Three Structured Notice/Status Slots
1. **Global System Slot** (top of shell, above inbox & main pane): Replaces `FreezeBanner`, `StallBanner`, and `DeployBanner` with one `SystemBanner` queue ordered by urgency (`frozen > stall > deploy action`). Non-urgent update progress stays in `DeployMark`.
2. **Thread Notice Slot** (directly under thread header): Shows at most **one** priority-ordered contextual bar at a time: `UndeclaredStrip` / `LeftoverStrip` > `HandoverLinkBar` > `ArrivedBar`, using `NoticeBar`.
3. **Thread Activity & Composer Status Zone**:
   - **Collapsible `ActivityBar`** (above conversation when active): Merges `PlanStrip` and `AgentsStrip` into one compact expandable strip ("Plan · 2/5 · 2 subagents") so they never double-stack two chrome bars above the conversation.
   - **Unified `ComposerStatusBar`** (directly above the composer): Merges `AgentStatus`, `WaitsStrip`, and active `ScheduledRule` items (armed watches, scheduled wakes, quota-reset wakes, `settleWhenDone`) into one clean list with consistent `Snooze until then`, `Cancel`, `Hand over…`, and `Restart agent` actions. Eliminates `AgentStatus`'s string-prefix deduplication against `WaitsStrip`, adds the missing `Cancel` action for `settleWhenDone` in `ThreadDetails`, removes dead non-`full` collapse state from `LiveViewPanel`, removes dead `onCancel`/`button` branches from `WakeChip`, and wires `SkillsButton` into `PhoneComposer` for parity with New Thread.

---

## Pillar 2 — One Shell, Routing, Modal Stack & Scope Filter

**Goal:** Align top-level navigation, URL routing, overlays, and filtering across Desktop and Phone.

### 2.1 Unified `AppRoute` (`home | thread | changes | settings`)
- Replace desktop's four independent pane variables (`view`, `board`, `gatedThread`, `dialog === "settings"`) with one discriminated `AppRoute` synced with browser history and URL query parameters on both fronts (`?open=<id>`, `?changes`, `?settings=<page>`).
- **Desktop Settings moves to the main pane** (just like `Changes` and `Thread`), eliminating stacked modals (`Settings` → `FolderPicker` → `Confirm`) and giving Usage charts, Host diagnostics, and Playbook editors full viewport space.
- **Lighthouse `BrandMark` → `home`** on both Desktop Rail and Phone Inbox header (clicking/tapping returns to Status/Home consistently).
- **Drop `peek` mode**: Selecting and pressing `Enter` or clicking a row opens the thread directly. `Esc` reduces to a clear, predictable three-step rule: close top modal/overlay → blur active text field (or stop a live run only when focused on Stop) → return focus to the inbox list / close open pane.

### 2.2 Single Modal Stack
- Move `folderPicker`, `confirm`, and `merge` onto the same modal stack as `new`, `snooze`, `picker`, and `handover`, deleting `openTraps()` and `folderPickRef` keyboard hacks in `app-keyboard.tsx`.

### 2.3 Shared `ScopeFilterBar` & Chrome Parity
- Extract one `ScopeFilterBar` (`Search` + `ProjectFilter` + `Host` toggle pills) shared by Inbox and `ChangesBoard` so host and project filtering work identically across threads and changes (keeping `Show ended` / `Show settled` as compact view toggles on `ChangesBoard`).
- Delete Phone's duplicate `More → Filter by project…` (`sheet: "filter"`); add inline search to `ProjectFilter` when `projects.length >= 9` on both fronts.
- Surface combined attention badges (`changesNeeds + settingsCount`) on Phone's top-level navigation / `More` trigger so `Changes` and `Settings` attention is never invisible on phone.
- Add a compact visual bulk-selection bar on Desktop when `picked.size > 0` (`Settle`, `Snooze…`, `Project…`, `Archive`, `Clear`) matching Phone's selection bar.
- Remove `theme` and `tool details` toggles from Desktop's `?` keybar and Phone's `More` sheet (their single authoritative home is `Settings → This device`), and remove the dead `.phone-only` `extra` slot from Desktop `Inbox`.

---

## Pillar 3 — Inbox Taxonomy, Single Vocabulary & Unified Host Popover

**Goal:** Make the inbox immediately scannable, linear, and free of duplicate telemetry.

### 3.1 Five Linear Inbox Sections (`g1–g5`)
Merge `Finished, unread` and `Finished, seen` into **`Finished`**, keeping exact visual = shortcut order:

| Shortcut | Section | Contents & Ordering |
|---|---|---|
| `g1` | **Your move** | Sub-groups: `Answer`, `Approve`, `Unblock`, `Settle` (with `Settle all` on `Settle`). |
| `g2` | **Finished** | Unread threads sorted first with bold title + unread dot (`Mark seen` / `Mark unseen` preserved), followed by seen threads; one consistent `Settle all` action (excluding unread threads on sweep, preserving V0.189 safety). |
| `g3` | **Moving without you** | Running, waiting, and queued threads. |
| `g4` | **Snoozed** | Folded by default. |
| `g5` | **Settled** | Folded by default. |

- Remove the split 10 s auto-hide timer (`inbox-autohide.ts`) so section open/closed state behaves identically whether toggled in the list or jumped to from the Rail.
- Unify `NeedsRowBody` and `OneRowBody` into one `ThreadRow` component with an optional inline action slot, eliminating inconsistent mixed densities in `Pinned`.
- Apply **`Your move`** consistently across Inbox, Home, Changes board, Catch-up block, JumpBar, and Invariants (replacing every remaining user-facing `"Needs you"` label).

### 3.2 Unified Queue Model & Interactive Rail Host Popover
- Normalize legacy `h.slots.waiting` into `h.queue` at the decode layer (`host-load.ts`) so the UI has **one** heavy-job queue model and **one** row status renderer (eliminating the four-way `und`/`heavy`/`job`/`slot` fallback chain in `row-ui.tsx`).
- Turn the Desktop Rail's host meter into a **click-to-open `AnchoredOverlay` popover** (replacing hover-only `HoverCard`) containing host load, provider quotas, leftover processes (`Keep`/`End`), undeclared heavy work, and interactive heavy-job queue controls (reorder, `Run now`, `Cancel`). On phone, tapping the host load indicator or `More → Host load` opens the exact same body in a `BottomSheet`.
- Remove `RailUndeclared` and `RailLeftovers` micro-buttons (surfaced as subtle state dots on the host meter that open directly to the popover).
- **De-duplicate Desktop `HomeScreen`**: When the Desktop inbox list is open, drop the redundant `NextDecision` top-3 list and `SystemStrip` `HostMeters`/`Quotas` (already visible in the adjacent Inbox and Rail), keeping `HomeScreen` focused on calm status (`AllClear`, offline alerts, and `Today` digest). Keep `NextDecision` when the inbox list is hidden (`\`) and on Phone Status.

---

## Pillar 4 — Unified `ActionCard` & Single Merge Flow

**Goal:** Collapse five divergent action UIs and four Merge paths into one orthogonal card grammar.

### 4.1 One Composable `ActionCard`
Built on `ui/Card`, `ActionCard` takes a `kind` body (`question | approval | merge | command`) and a unified `ActionRow` (`primary`, `secondary`, `danger`, `githubMerge` + `Check now`, `copy`, `changeLine`, `ruleOffer`, busy state, keyboard `Enter` on desktop):
- **Thread Dock**: Renders `ActionCard` for active Decisions (`ask`, `approval`, `effect`) and required `DockRun` commands through one shell.
- **Inline Run Cards & `NextSteps`**: Inline `RunCard` uses the same `ActionCard kind="command"`. Optional run chips in `NextSteps` expand a compact `ActionCard` rather than reusing `DockRun chip` outside the dock.
- **`ChangeCard`**: Replaces its hand-rolled `NeedLine` and `OfferBar` merge/decline/`ChangeLine`/GitHub-refresh logic by embedding `ActionRow` / `ActionCard`.
- **Single Merge Flow**: Unify sensitive-PR warnings (`Callout tone="err"`), `MergeBrief`, and optional merge-method picking across `ActionCard`, `ChangeCard`, `PrView`, and `MergeDialog`.

### 4.2 Desktop & Phone Card Parity
- Show `+{more} more` queued decisions on Phone just like Desktop.
- On Phone, keep the thread tabs and conversation/PR scrollable above a collapsible docked `ActionCard` rather than replacing the entire thread body with a one-line `.m-peekc` stub when `cardOpen` is true.
- Reconcile `ui/FyrCards.tsx`: either back `ActionCard` and `ChangeCard` directly with its primitives (`OptionGrid`, `CommandBlock`, `StageTrack`) or delete unused showcase duplicates.

---

## Pillar 5 — Consolidated Settings IA (8 → 6 Pages) & Flat New Thread

**Goal:** Eliminate cross-page Settings ping-pong, deep fold nesting, and nested New Thread sub-forms.

### 5.1 Six Settings Pages (Two Scopes)

| Scope | Page | Absorbs / Owns |
|---|---|---|
| **Only on this device** | **This device** | Notifications, Theme/Skin, `Show tool details`, hidden hosts/projects on this device, front connection info. |
| **On your hosts** | **Sign-in** | Paired devices, pending sign-in approvals, `AddDeviceQR` (shared component), auth policy. |
| **On your hosts** | **Hosts** | All hosts + `hosts/add` sub-page (replaces scroll-to-`PeersPanel`). Each host opens a **4-tab detail view**: `Overview & Setup` (absorbs `Setup` checks + links to `AddDeviceQR`), `Updates & Automation` (absorbs host `Auto-update` and `Freeze`), `Load & Diagnostics` (load, guard, leftovers, undeclared, invariants), `About` (look, device visibility, version). |
| **On your hosts** | **Providers** | Accounts, models, endpoints, and `"Fyr's own calls"` in one unified group (read-only summary + link for group/project policies). |
| **On your hosts** | **Projects** | Projects, Project Groups, and repo-level Auto-merge rules. `ProjectEditor` flattens from 9 folds into **4 tabs**: `General` (identity, folder, group/hosts, device visibility), `Agents & Policy` (single authoritative home for provider policy, priority, `Without asking`, repo auto-merge), `Playbook`, `Schedule & Lifecycle` (quiet hours, archive, delete). |
| **On your hosts** | **Usage** | Single authoritative home for detailed live quotas and token/cost analytics. |

- Legacy Settings URLs (`?settings=setup/<host>`, `?settings=automation/<host>`, `?settings=hosts/<host>/leftovers`) transparently redirect to their new tabbed destination so deep links and bookmarks never break.
- **Eliminate Phone `MProject`**: Route `projects/<id>` inside `<Settings>` on Phone just like `projects/new` and `projects/group/<id>`, fixing the missing `allHostsCtx` bug and removing the module-global `DRAFTS` unmount workaround.

### 5.2 Flat `NewThreadFormView`
- Merge `NewThreadDialog` and `MNew` into one shared `<NewThreadFormView phone={...} />` (only the outer container — `Modal` vs. `m-screen` — and attachment picker differ).
- Open project selection (including `New project`) via `ProjectPicker` in a standard `AnchoredOverlay`/modal step instead of nesting inline `ProjectList` + `NewProjectStep` with competing `Create project` vs. `Create project and start` buttons.
- Tuck the `Folder` override into `More` when a project is already chosen (since it defaults to the project's folder), keeping the primary form compact (`Host` when multi-host → `Project` → `Prompt` + `Attach` → `Agent` → `More`).

---

## Pillar 6 — CSS & `ui/` Primitive Convergence

**Goal:** Collapse three competing CSS layers into one clean token-driven system.

- Migrate remaining raw `<button class="btn">` and legacy `.ask`/`.runc`/`.op` markup onto `web/src/ui/` components.
- Dissolve the `:not(.ui-*)` exclusion patch layers in `web/src/app/warm.css` and `web/src/app/refresh.css` into the base tokens (`ui/themes.css`) and component rules (`ui/components.css`), respecting the CSS `@layer` cascade introduced by `hardening/css-layers-contrast-menus`.
- Delete unused dead CSS classes and showcase-only duplicates while keeping all six skins in light and dark modes verified by `lamp.test.ts`, `state-colors.test.ts`, `type-scale.test.ts`, and `space-scale.test.ts`.

---

## Implementation Sequence & Dependency Graph

To avoid rebase collisions with the active frontend `hardening/*` branches (`t_0c7f764ebe3a3392` and its children), implementation begins once those hardening PRs merge to `main`, delivered as six focused PRs in three waves:

| Wave | Branch / PR | Pillar | Depends On |
|---|---|---|---|
| **A** | `ux/primitives-and-notices` | Pillar 1: Shared primitives + 3-slot notices & unified waits | Hardening PRs merged |
| **A** | `ux/shell-routing-scope` | Pillar 2: Unified `AppRoute`, desktop main-pane Settings, modal stack, `ScopeFilterBar`, drop `peek` | Hardening PRs merged |
| **B** | `ux/inbox-vocabulary-queue` | Pillar 3: 5-section `Finished` inbox (`g1–g5`), `"Your move"` vocabulary, interactive Rail host popover, Home de-dup | Wave A (`AnchoredOverlay`, `AppRoute`) |
| **B** | `ux/action-card-and-merge` | Pillar 4: Unified `ActionCard`, single Merge flow, phone scrollable card dock | Wave A (`AnchoredOverlay`, `Disclosure`, `CopyButton`) |
| **B** | `ux/settings-ia-and-new-thread` | Pillar 5: 6-page Settings IA, 4-tab Host & Project editors, remove `MProject`, flat `NewThreadFormView` | Wave A (`AppRoute`, modal stack) |
| **C** | `ux/css-convergence` | Pillar 6: Complete `ui/` adoption and dissolve `:not(.ui-*)` legacy CSS patch layers | Wave B |

**Consequences.**

- Every core UX concept has exactly one primitive, one place, and one name across desktop and phone.
- Adding a future thread action, notice, host metric, or project setting means plugging into `ActionCard`, `NoticeBar`, the Rail host popover, or one of the four Project/Host tabs — not inventing a new bar, dialog, or Settings page.
- Existing deep links (`?open=`, `?changes`, `?settings=setup/...`, `?settings=automation/...`) and wire DTOs remain backward-compatible.
