# V0.github-merge-recheck: Merge on GitHub cards re-check GitHub on return and offer a Check now button

→ V0.workflow-scope, 5.10, U26, V0.quiet-void-notyet, V0.merge-settle, V0.merge-then-stage. *Amends V0.workflow-scope (5) and 5.10.* (#926)

When a PR edits `.github/workflows/` and Fyr's `gh` login lacks the `workflow` scope (`V0.workflow-scope`), its merge card shows **Merge on GitHub**, **Not yet** and **Change…**. After merging on GitHub and returning to Fyr a few seconds later, the card stayed open in Needs you until the next periodic poll, with no way to ask GitHub right away. That tempted the owner to use **Change…** to dismiss the card, which recorded a failed effect, dropped `SettleOnLand` / `ThenOnLand`, and woke the agent as if changes were requested.

(1) **Refresh on return.** On every `missingScope` merge surface — the desktop decision card, the phone decision card, and the change card's need strip (shared by desktop, phone and board) — clicking **Merge on GitHub** (left click or middle click) arms a return-to-Fyr listener for that change. When the owner returns (`window` `focus` or `document` `visibilitychange` becoming visible), the client dispatches `change.refresh { change }` (`EffectChangeRefresh`), which kicks the PR poller immediately. The arm is bounded and debounced:
- A stray `focus` within the click gesture (`< 500 ms` without an intervening `blur` or `hidden` state) does not fire.
- Rapid paired events (`visibilitychange` followed by `focus`) debounce within `3 s`.
- One click fires at most `3` automatic return checks and expires after `10 min`, or as soon as the card unmounts or switches to another change.

(2) **Non-destructive Check now button.** The same three surfaces show a secondary **Check now** button beside **Merge on GitHub** (`title` on desktop, secondary note on phone: "Ask GitHub whether the PR merged."). Pressing it dispatches `change.refresh { change }` immediately without declining the ask, waking the agent, or marking the PR merged on trust. While the refresh is in flight it shows a spinner (`Checking…`) until `pr.checkedAt` updates or a `4 s` fallback elapses. Pressing **Check now** also updates the return-refresh debounce clock so a trailing focus event does not double-fire.

(3) **GitHub stays the source of truth.** Neither the return refresh nor **Check now** ever marks a PR merged on trust or closes the ask directly. When the poller observes the PR merged on GitHub, the reducer closes the ask as void (`done: true`, queued as Next with no wake per `V0.quiet-void-notyet`), and any `SettleOnLand` (`V0.merge-settle`) or `ThenOnLand` (`V0.merge-then-stage`) fires normally.

(4) **No interruption (U26).** Neither arming the listener nor a return-triggered refresh ever moves focus, opens a dialog, touches composer or **Change…** text, or changes keyboard shortcuts (`1` remains a no-op on a `missingScope` merge card, `2` remains **Not yet**, and `Enter` on the card remains a no-op with no primary choice).

Tests: `web/test/workflow-scope.test.ts` (return-refresh state machine: arm, leave, return, debounce, max checks, window expiry, manual check, change id wiring); `internal/core/workflowscope_test.go` (`TestWorkflowScopeRefreshObservesMergeAndFiresLandIntents`: `change.refresh` emits `EffectChangeRefresh`, and observing the PR merged closes the ask as quiet void `done: true` while firing `SettleOnLand` and `ThenOnLand`).

*Amended by V0.merged-card-goes: coming back to Fyr reads the PR of every merge card on screen, with no click on Merge on GitHub first.*
