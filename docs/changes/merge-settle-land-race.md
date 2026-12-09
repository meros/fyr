# V0.merge-settle-land-race: a `settle: true` or `then: "<stage>"` merge result stays quiet even when the PR landing is observed first

→ V0.merge-settle, V0.merge-then-stage, SPEC 5.10, 5.12. Closes #931.

Why: when an agent asks to merge with `settle: true` or `then: "<stage>"`, Fyr promises not to wake the agent on the merge's success. `runFyr` deferred `e.OnPR(threadID)` inside `runFyr`, so the poller kick ran before `e.land` reduced `effect.result`. When that kick — or a concurrent periodic GitHub poll — observed the PR merged first, `settleOnLand` / `armThenOnLand` cleared `c.SettleOnLand` / `c.ThenOnLand`; `reduceEffectResult` then saw neither, omitted `"settles"` / `"then"` from the event, and `resultNotices` queued a Wake notice that started a wasted turn.

(1) **Poll after landing.** `e.OnPR(threadID)` for an `OnPR` Fyr effect now runs in `e.land` after `e.Apply(KindEffectResult)` finishes, not in a `defer` inside `runFyr`.

(2) **Race-proof effect result.** When a merge effect starts (`markMerging`, covering owner approval, auto-merge, card press and PR-tab merge), the `Effect` records the change's settle / then intent (`Settle`, `Then`). In `reduceEffectResult`, `settlesOnLand` and `thenOnLand` still see it if the change already landed (`c.landed() && !c.Phase.Ended()`) and consumed `c.SettleOnLand` / `c.ThenOnLand` from a concurrent poll before `effect.result` arrived. Failed merges, declines, and merges without `settle` / `then` wake as before.

(3) **Tests.** `internal/core/settleonland_test.go` (`TestMergeAskWithSettleObservedMergedBeforeEffectResultDoesNotWake`), `internal/core/thenonland_test.go` (`TestMergeAskWithThenObservedMergedBeforeEffectResultDoesNotWake`), `internal/engine/merge_settle_test.go` (`TestMergeOnPRRunsAfterEffectResultLands`, `TestMergeConcurrentPollBeforeEffectResultDoesNotWake`).
