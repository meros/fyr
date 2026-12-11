# V0.train-notice-wake: a merge-train notice wakes the agent only when it has something to do

→ amends V0.merge-train and SPEC 8.4. Closes #995.

Why: a member that passed a train while its merge ask was closed (it had closed on a red runner check) got its pass as a `next` notice, so its agent, which had ended its turn to wait, slept until the owner wrote. Its watch on `checks ok` never fired either, because a failed runner check still counts beside the train's green `local/test` (V0.ci-superseded-checks). A member left out for a conflict was woken by every train (the dedupe reads status and reason, and the reason names the train), also when its open merge ask was about to close with "it conflicts with main. Next: rebase", and after the agent had already rebased.

(1) **A pass with no merge ask open wakes once per head.** `train.observed` with status ok on a change with no merge ask open or held records the head in `Change.TrainTold.Passed`. The notice then wakes the agent and says what to do: ask for the merge again on that head, or, when runner checks failed on it, re-run them first (`gh run rerun <run-id> --failed`), since the train's `local/test` does not outvote them. A pass while an ask is open stays `next`. Fyr never opens the ask itself: the owner's merge press stays.

(2) **A left-out for a conflict wakes at most once per head.** The engine marks it `conflict` on `train.observed`. It wakes the agent, and records the head in `Change.TrainTold.LeftOut`, only when no merge ask is open (its gate tells the conflict), Fyr reads no conflict on the PR (the conflict fact wakes it), no earlier left-out woke it on this head, and the change's newest revision is that head (the agent did not move on). Otherwise it is `next`. A train the member broke still wakes every time.

The train condition on the row is unchanged.

Tests: `TestTrainNoticeWakesOnlyWithSomethingToDo` (`internal/core/train_test.go`).
