# V0.after-steps: the steps after a kind's Reduce are one ordered table with a reason per row, and the notice rules read the reduce's clock

→ SPEC 5 (the reducer), A2, V0.101, V0.waits-strip.

No behaviour changes.

(1) **One table.** `ReduceIn` ran about twenty steps from different parts of core after the kind's own Reduce (merge in flight, filing, void asks, unpark, the Rules, quota and overload retries, held messages, done marks, the merge gate, settle on land, Stopped, no progress, lost reports, split, the notices, wake and settle when done, merge in text, the auto title, unshelve). Their order lived only in inline comments. They are now `afterSteps` in `internal/core/after.go`: each row has a name, a one-line `Why` ("after X because Y") and its work, and `ReduceIn` runs the table. `TestAfterStepsOrder` pins the order, so a move edits the table and the test together.

(2) **Why asks are voided twice.** `void.ended` runs before the Rules: an ask on an ended change or a closed PR is void, and `quota.continue`, `overload.retry` and `held.release` act only on a thread with no open ask, so a void ask left open would hold a quota wait past its reset. `void.done` runs after `done`: the Rules can end a change (a deploy watch's end), and the done mark that makes an ask on it void exists only after `done`. Neither can go: `TestVoidAskDoesNotBlockQuotaContinue` fails without the first, and the void-ask tests fail without both.

(3) **The clock.** The `cancelWait` notice read `time.Now()` inside the reducer, because a notice rule got no clock. `Reduced` now carries `Now`, the reduce's clock, and that rule and `project` read it. `TestCoreReadsNoWallClock` fails on any `time.Now`, `time.Since` or `time.Until` in package core outside tests.
