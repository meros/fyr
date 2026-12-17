# V0.ux-primitives-and-notices: shared UI primitives (`AnchoredOverlay`, `Disclosure`, `CopyButton`, `NoticeBar`) and 3-slot notices

→ implements Decision 0049 (`docs/decisions/0049-orthogonal-ux.md`) Wave A, Pillar 1. Amends V0.39, V0.143, V0.147, V0.164, V0.176, V0.update-off-top, V0.waits-strip, V0.agent-plan, V0.new-thread-skills.

Why: overlays, disclosures, copy controls, and status/notice strips had been implemented three to five separate ways across desktop and phone, stacking competing bars above and below conversations and drifting in accessibility and touch ergonomics.

1. **Four shared primitives in `web/src/ui/`** (exported from `web/src/ui/index.ts`, styled in `@layer components` in `web/src/ui/components.css`, with zero circular runtime dependencies):
   - **`AnchoredOverlay`**: responsive overlay rendering a positioned popover (`HoverCard` + `usePopoverDismiss`) on desktop when anchored, a centered `DialogScrim` when unanchored, and a portaled `BottomSheet` with Back layer on phone. Replaces the duplicated desktop/phone overlay switches in `DeskDetails`/`MThread`, `ThreadMeters`, `ThreadHeavyChip`, `DeployMark`, `ChangeMoreSheet`, and `MergeDialog`.
   - **`Disclosure`**: accessible disclosure built on native `<button aria-expanded>` (`variant: "inline" | "row" | "card"`), replacing `<details class="eff-det">`, `<details class="runc-fold">`, `<details class="chdone">`, `<div role="button">` + `keyActivate` in `tool-calls-ui.tsx` and `conversation-ui.tsx`, and `FailureDetails`/`DetailsToggle`.
   - **`CopyButton`** + **`CodeWell` `copy` prop**: single copy control built on `ui/Button` with copied feedback, timer cleanup, and optional error fallback, replacing `CopyCmd`, `tool-calls-ui` `CopyButton`, inline folder copy in `ThreadDetails`, `CopyId` in `settings-hosts.tsx`, and ad-hoc copy state in `setup-ui.tsx`.
   - **`NoticeBar`** + **`useDismissedKey`**: composable horizontal notice strip with shared localStorage dismissal state.
2. **Three structured notice and status slots** (all obeying SPEC U26: arriving notices never steal focus, alter an active input, or open a dialog):
   - **Global System Slot (`SystemBanner`)**: replaces `FreezeBanner`, `StallBanner`, and `DeployBanner` with one urgency-ordered queue (`frozen > stall > deploy action`); non-urgent update progress remains in `DeployMark`.
   - **Thread Notice Slot (`ThreadNoticeSlot`)**: shows at most one priority-ordered contextual bar under the thread header (`UndeclaredStrip > LeftoverStrip > HandoverLinkBar > ArrivedBar`) built on `NoticeBar`.
   - **Thread Activity & Composer Status Zone**:
     - Collapsible **`ActivityBar`** merges `PlanStrip` and `AgentsStrip` into one compact expandable strip (`Plan · 2/5 · 2 subagents`) so they never double-stack.
     - Unified **`ComposerStatusBar`** directly above the composer merges `AgentStatus`, `WaitsStrip`, and active `ScheduledRule` items (armed watches, scheduled wakes, quota-reset wakes, `settleWhenDone`) with consistent `Snooze until then`, `Cancel`, `Hand over…`, and `Restart agent` actions, deduplicating by structured `rule` ID and `attention.kind` rather than string prefixes. Adds the missing `Cancel` action for `settleWhenDone` inside `ThreadDetails`.
3. **Targeted cleanups**: removed dead non-`full` collapse code in `LiveViewPanel` (`web/src/view-ui.tsx`), removed dead `onCancel`/`button` branches in `WakeChip` (`web/src/wake-ui.tsx`), and wired `SkillsButton` (`compact`) into `PhoneComposer` for parity with New Thread.
