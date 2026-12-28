# V0.standstill-push-flake: the held-goal push tests wait for the push to be held, not for 50 ms

→ tests only. No rule change.

**The flake.** `TestOwnerLedWorkspaceStandstillPush` (`internal/front/notifygoal_test.go`) failed now and then in a loaded run with `after quiet hours workspace push: []`. The test sets `NotifyDelay` to 10 ms, lets a workspace come to stand still in quiet hours, and slept 50 ms of wall time for the delay to run out and the push to be held. Then it ended the quiet hours and flushed the held pushes. On a busy machine the delay's timer had not run after 50 ms, so the flush found nothing.

**No push is lost.** With the sleep taken out, the flush found nothing in 50 of 50 runs, and each time the push then went out once by itself: the delay reads the quiet hours when it runs out, finds them over and sends. A push that is held just after a flush goes out with the next one, at most `notify.Tick` later. So the product code is unchanged.

**The fix.** The test runs in a `testing/synctest` bubble. Its clock moves only when every goroutine in it waits, so the sleep past the delay ends only once the push is held. Two neighbours in the file slept the same way, `TestHeldGoalPushesOnlyWhenItStandsStill` and `TestHeldGoalPushesAFailedProductionDeploy`, to show that no push comes. There a late push could be missed, or counted in the next step; they run in a bubble too.
