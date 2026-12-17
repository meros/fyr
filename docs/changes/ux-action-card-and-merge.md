# V0.ux-action-card-and-merge: unified `ActionCard` / `ActionRow`, single Merge confirmation flow, scrollable phone card dock, and reconciled `FyrCards`

→ implements Decision 0049 (`docs/decisions/0049-orthogonal-ux.md`) Wave B, Pillar 4. Amends V0.27, V0.59, V0.101, V0.149, V0.one-decision, V0.next-step-dock, V0.next-step-chips, V0.sensitive-pr, V0.dialogs-review, V0.phone-ergonomics.

Why: five separate action surfaces (`DecisionCard`/`MAllow`, `AskCard`/`MAsk`, `DockRun`/`RunCard`, `NextSteps` inline `DockRun`, and `ChangeCard` `NeedLine`/`OfferBar`) and four divergent Merge flows duplicated GitHub-refresh, `ChangeLine`, button busy state, and sensitive-PR warnings; on phone, an expanded decision card hid the thread tabs and replaced the entire conversation behind a one-line `.m-peekc` stub, while `web/src/ui/FyrCards.tsx` held unused showcase duplicates.

1. **One composable `ActionCard` + generalized `ActionRow` (`web/src/ui/ActionCard.tsx`)** exported from `web/src/ui/index.ts`:
   - `ActionCard` builds on `ui/Card` (`kind: "question" | "approval" | "merge" | "command"`) with a shared header, `+{more} more` queued badge on both desktop and phone, optional collapsible toggle, `data-fyr-busy` SPEC U26 guard, and `cardKeys` keyboard support on desktop.
   - `ActionRow` generalizes primary, secondary, danger, ghost, and `CopyButton` (`kind: "copy"`) actions, `githubMerge` + `Check now` (`useGitHubMergeRefresh`), inline `ChangeLine`, `RuleOfferBox`, busy state, desktop `<Kbd>` hints, and phone touch notes.
   - Routes all five surfaces through `ActionCard` / `ActionRow`:
     - **Thread Dock**: active Decisions (`DecisionCard`, `AskCard`, `MAsk`, `MAllow`) and required `DockRun` commands share one docked `ActionCard` shell across desktop and phone (collapsible on phone).
     - **Inline Run Cards & `NextSteps`**: inline `RunCard` and `ProseCommand` use `ActionCard kind="command"`; optional run chips in `NextSteps` expand a dedicated `CompactRunCard` (`ActionCard kind="command"`) instead of reusing `DockRun chip` outside the dock.
     - **`ChangeCard` (`web/src/offers-ui.tsx`)**: `NeedLine` and `OfferBar` embed `ActionRow` (removing duplicated GitHub-refresh, decline, and `ChangeLine` plumbing).
2. **Single Merge confirmation flow (`web/src/merge-ui.tsx`, `web/src/pr.ts`, `web/src/app-cards.tsx`, `web/src/offers-ui.tsx`, `web/src/pr-ui.tsx`, `web/src/decision-card.tsx`)**:
   - Unified `SensitiveCallout` (`Callout tone="err"`), `MergeBrief`, and `MergeMethodPicker` across `ActionCard`, `ChangeCard`, `PrView`, and `MergeDialog` (which already uses `AnchoredOverlay` from Pillar 1).
   - Shared `findMergeDecision` helper connects a thread's open `pr.merge` decision (its `MergeBrief` and `done` precondition) to `ChangeCard`, `PrView`, and `MergeDialog`.
3. **Scrollable phone card dock & parity (`web/src/phone.tsx`, `web/src/phone-cards.tsx`, `web/src/phone.css`, `web/src/ui/components.css`)**:
   - Keeps `.m-tabs`, `ActivityBar`, and `<ThreadTabBody>` (conversation / PR / changes / view) visible and scrollable above the collapsible docked `ActionCard`, removing the `.m-peekc` stub.
   - Preserves SPEC U26 `data-fyr-busy` guards across desktop and phone cards and the `focusOtherRef` guard on phone `MAsk`; arriving cards while typing still start folded above the composer without taking focus.
4. **Reconciled `web/src/ui/FyrCards.tsx` (`web/src/ui/index.ts`, `web/src/ui/workbench.tsx`)**:
   - Backed `AskCard` / `MAsk` with `OptionGrid` and `ChangeCard`'s `StageTrail` with `StageTrack`.
   - Deleted showcase-only duplicates (`CommandBlock`, `OfferBar`, `MessageBubble`) and updated `web/src/ui/workbench.tsx` to showcase production `ActionCard` + `ActionRow`.
