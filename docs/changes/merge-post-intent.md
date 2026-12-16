# V0.merge-post-intent: every merge ask names its post-merge intent (`settle`, `then`, or `after`), and `settle_request` steering covers Q&A and cancelled tasks

→ V0.merge-settle, V0.merge-then-stage, V0.settle-request, V0.settle-offer-your-move, SPEC 5.12, 7.6. Closes #1053.

Why: merge asks frequently omitted both `settle: true` and `then: "<stage>"`, leaving Fyr unable to tell whether the agent planned follow-up work after the merge and causing unnecessary wake-ups whose only action was calling `settle_request`. Separately, agents hesitated to call `settle_request` after answering standalone Q&A or research turns and when the owner cancelled or paused a task, leaving finished threads sitting in the inbox even though settle offers now sit in their own Settle group.

(1) **Required post-merge intent.** `change_request {ask: "merge"}` adds `after` (a short one-line description of what the agent will do right after the PR lands, for example `"cut release tag and verify next build"` or `"open cleanup PR"`). A merge ask must pass **exactly one** of `settle: true`, `then: "<stage>"`, or a non-empty `after: "<short next step>"`. Passing none is refused with an error naming all three options; passing more than one is refused; passing `after` on a non-merge ask is refused.

(2) **Stored and shown.** `Change` keeps `afterOnLand` (whitespace collapsed to one line and truncated to 200 bytes, like `settle_request`'s `why`, omitted in JSON when empty so stored threads without it load cleanly). `fyr_state` (`StateText`) and `change_list` (`ChangeLine` and full JSON) include it so Fyr and the owner know why a thread stays open after merge. Unlike `settle` and `then`, `after` wakes the agent on the merge's success as before.

(3) **Dropped.** The `after.land` post-reduce step clears `afterOnLand` when the change lands, ends, is dismissed, or no longer has an open/held merge ask or a merge in flight (refused, failed, declined, void, or closed by the gate). Updating the ask's intent on the same change replaces any prior `settleOnLand` / `thenOnLand` / `afterOnLand`.

(4) **Steering.** `promptMerge` and `change_request`'s description and schema document the required `settle` / `then` / `after` choice. `promptSettle` and `SettleRequestDesc` steer agents to call `settle_request {why}` after answering standalone Q&A or research turns too (unless actively waiting on an answer or a check) and when the owner cancels or pauses a task, noting that settle offers sit in their own Settle group where the owner can reply or sweep them in one click.

(5) **Tests.** `internal/core/afteronland_test.go`, `internal/engine/merge_after_test.go`, `internal/agent/prompts_settle_request_test.go`.
