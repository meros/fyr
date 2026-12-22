# V0.settle-subgroup: explicit settle offers get their own Settle sub-group and Settle all button; Seen drops Settle merged

*Amended by V0.hold-and-stopped: no bulk settle takes a thread on hold, and Finished's Settle all reaches delivered threads only.*

→ V0.settle-offer-your-move, V0.your-move, V0.row-group-code, V0.162, V0.web-review-fixes (10). *Amends V0.settle-offer-your-move (2), V0.your-move (2), V0.row-group-code (2) and V0.162 (1, 4).*

*Cause:* a merged PR does not mean a thread's work is over—threads often continue with post-merge verification, release steps, or follow-up changes—so offering a bulk "Settle merged" sweep on the Seen header risked settling unfinished work. Meanwhile, explicit agent `settle_request` offers sat mixed into `Your move → Approve` beside tool approvals, merge asks and run requests, and could only be settled one by one.

(1) **Group code (`GroupSettle`).** `ClaimSettleOffer` emits `GroupSettle = "settle"` instead of `GroupApprove` (`internal/core/attention.go`, `internal/core/claims.go`, `internal/core/thread_invariants.go`, `docs/API-v0.md`).

(2) **Your move order.** `Your move` renders its groups in order: **Answer** → **Approve** → **Unblock** → **Settle** (`web/src/rows.ts`). The Status screen keeps the same order (`web/src/home.ts`).

(3) **No "Settle merged" in Seen.** The Seen header's "Settle merged" button and `mergedToSettle` are removed on both desktop and phone. `⇧E`, single-row Settle, and phone multi-select are unchanged.

(4) **"Settle all" on the `Settle` sub-group header.** On both desktop and phone, the `Settle` sub-group header in `Your move` shows a secondary **Settle all** button whenever at least one unpinned thread in that `Settle` group is settleable (`settleGroupToSettle` in `web/src/store.ts`; hidden on the phone while in selection mode). Pressing it settles only the threads in that `Settle` sub-group through `settleBulk` (`V0.162`): pinned threads are kept and counted in the toast, Undo restores the settled threads, and `Answer`, `Approve` and `Unblock` threads are untouched. Both fronts disable the button with a loading state while the request is in flight and stop click propagation; the phone button keeps a 44 px touch target.

(5) **Tests.** `internal/core/attention_group_test.go`, `internal/core/attention_settle_offer_test.go`, `web/test/your-move.test.ts`, `web/test/settle-request.test.ts`, `web/test/store.test.ts`, `web/test/home.test.ts`, `web/test/layout.e2e.mjs`.
