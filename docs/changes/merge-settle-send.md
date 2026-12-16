# V0.merge-settle-send: only an owner message drops `SettleOnLand`, and it tells the agent when it does

→ amends V0.merge-settle (4) and SPEC 7.6. Closes #1052.

Why: `sendApply` called `revive` unconditionally, which ran `dropSettleOnLand` even on another thread's `thread_send` (`from != ""`). A sibling FYI silently erased `SettleOnLand` on a pending or in-flight merge ask, so the landing woke an agent that thought Fyr would settle the thread. And when the owner did send a message while a merge ask or in-flight merge carried `settle: true`, dropping `SettleOnLand` gave the agent no notice that it now had to call `settle_request` when done.

(1) **Owner messages only.** `dropSettleOnLand` runs only when `a.Str("from") == ""` (an owner message, matching `dropNotYet` in `V0.quiet-void-notyet`), never in `revive` and never on a sibling `thread_send` (`from != ""`). `revive` still clears `t.SettleAsk` on new runs.

(2) **Notice on drop.** When an owner's `thread.send` clears a non-nil `SettleOnLand` on a change whose merge ask is still alive or in flight (`mergeAskAlive(t, c) || c.InMerge()`), `ownerNotices` enqueues a `Next` notice (`owner:settle-on-land:<change>`) naming the change so the agent learns in that turn that `settle: true` was cleared and to call `settle_request` when done. No notice is queued when no merge ask is alive or in flight, or when `SettleOnLand` was already nil.

(3) **Tests.** `internal/core/settleonland_test.go` (`TestThreadSendKeepsSettleOnLand`, `TestOwnerMessageDropsSettleOnLandWithNextNotice`, `TestOwnerMessageWithoutAliveMergeAskNoNotice`).
