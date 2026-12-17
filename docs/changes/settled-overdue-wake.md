# V0.settled-overdue-wake: an overdue wake-up does not bring a settled thread back

→ SPEC 7.4, amends V0.settle-keeps-wake.

**Why.** V0.settle-keeps-wake stopped settle from suspending a wake-up, and made a wake-up that fires on a settled thread clear the settle. When a host installed that build, the first evaluation of every thread recomputed the suspensions with the new rule. Wake-ups that settle had suspended under the old rule, weeks before, were resumed. Their times had long passed, so they all fired within a second and unsettled their threads. The owner had settled those threads by hand, knowing the old rule would drop the wake, and had to settle about 25 of them again. A host that is down when a settled thread's wake-up comes due would do the same on a smaller scale when it starts.

(1) **The rule.** A wake-up (V0.settle-keeps-wake: the agent's or the owner's watch on `at` or `quota`, then notify) on a settled thread fires only when it is at most 1 h late (`SettledWakeLate`). One overdue by more is dropped without firing: the thread stays settled. The hour covers a restart, an update or a short sleep of the host. Whatever was suspended under the old rule is covered, since only the time is read.

(2) **Where.** `EvalRules` drops them first, before any Rule is resumed or evaluated (`dropOverdueWakes`), so a resumed watch never gets the chance to fire. An unsettled thread is not affected: its wake-up fires late, as before.

(3) **Told.** Each drop is the event `rule.dropped` (rule, its time, its note, the reason). The agent gets a notice of the new rule `watch.dropped` at its next run ("Your watch w_1 (due Nov 17 09:00 UTC) was dropped without firing: it came due while the thread was settled. Its note: …"). It is `next`, so it wakes nothing and does not unsettle the thread.

(4) **A far wake-up and the agent's session.** A wake-up that fires on time brings the thread back however far ahead it was. The agent's CLI may have deleted the session's transcript by then (claude deletes transcripts after `cleanupPeriodDays`, 30 by default and often set lower). The resume then fails with "No conversation found", and the thread shows that failure as any failed start does. How the thread starts again without its transcript is a separate change. Until then, an agent that arms a wake-up more than a few days ahead should put what it needs into the note: the PR, the branch and the check to run.

Tests: `TestOverdueWakeOnSettledThreadIsDropped`, `TestLateWakeWithinGraceStillFires`, `TestLegacySuspendedWakeDoesNotUnsettle` (the incident: a wake suspended by settle under the old rule, a month overdue), and the `watch.dropped` row of `TestNoticeRules`. The first and third fail without the fix.
