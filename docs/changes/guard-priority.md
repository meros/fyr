# V0.guard-priority: the memory guard keeps the high project's job running and freezes the low one first, and a high job always goes ahead of a low one in the queue

→ V0.project-priority, V0.guard-wake (E4), V0.oomd-frozen-work, V0.oomd-oldest, V0.164, decision 0029 (S3), V0.guard-refreeze, V0.load-sim. *Amends V0.guard-wake E4 (the oldest hold always runs) and V0.project-priority (RankAfter between high and low).*

(1) **Why.** Project priority already ordered the heavy queue, the gate's release and the CPU weights, but not the memory guard: it froze the job that grew most and always let the oldest hold run, whatever project it belonged to. When a high project's job and a low one's did not fit in memory together, the high one was frozen as often as the low one. In the load sim two such jobs take 18 min together. One after another they take 20 min, and either one alone takes 10. The queue had a gap too. A new high waiter went ahead only of low waiters that had waited less than `RankAfter` (20 min). On a busy day a dozen low jobs had each waited over an hour, so every high job went to the back. Replaying a day's admissions with high always first cut the high jobs' waits from about 10 h in total to about 1 h (the longest from 104 to 12 min). The low jobs' total wait rose by about a tenth.

(2) **The guard.** Each place that picks what to freeze, wake or end now looks at the project rank first and then applies the old rule:
- *Jobs* (`freezeVictim`): the lowest rank is frozen first. Within one rank, the job that grew most goes first, as before. The job that always runs is the oldest of the highest rank present, not simply the oldest. When undeclared work of a higher rank runs, no job is kept, so a lone low job is frozen.
- *Undeclared work* (`freezeUndeclared`): of the flagged threads, the lowest rank goes first, then the newest. Undeclared work still goes before a job of its own rank or a higher one. It waits behind a job of a lower rank.
- *Wake* (`wake`): the freeze of the highest rank wakes first, the oldest of equals. Before, the oldest freeze always woke first.
- *End before oomd* (`endBeforeOomd`): the frozen work of the lowest rank is ended first, then the one holding the most memory. Of running work, the oldest of the highest rank is ended last. The near-limit protection itself is unchanged.
- *Unchanged:* `MaxFrozen`, the thaw cap and turns. Turns are the parts of one thread, so they share one rank.

With every thread at the same rank the guard decides exactly as before. Every row of the sim table without ranks is the same, number for number.

(3) **The queue.** High goes ahead of low however long the low job has waited. `RankAfter` stays for high against normal and normal against low. A thread outside any project is neither the owner's work nor what they marked last, so it is late but never starved. A queue is one line, so a new high waiter is never placed behind the first low waiter. That holds even when an old normal waiter stands behind that low one: the high job then passes it too. The backfill cap gets the same rule: a low job never backfills past a high head, even under `BackfillPasses`, because its estimate can be wrong and the high job's wait matters more. An instant class still backfills, since it costs about nothing. The gate's release (`gateBefore`) already put the higher rank first with no time limit.

(4) **The sim.** New rows have one low project's job ("home", starting at 0) and one high project's job ("work", starting 20 s later), each learned at 1.5 GB. `TestSimGuardPriority` runs each row with the ranks and again without them (all normal):

| row | high job: ranks / no ranks / alone | low job: ranks / no ranks / alone | all done | serial | no Fyr |
|---|---|---|---|---|---|
| rank-apart (2 × 7 GB) | 10 / 18 / 10 min | 18 / 10 / 10 min | 18 min | 20 min | 54 min |
| rank-bg (the same, background jobs) | 10 / 18 / 10 min | 18 / 10 / 10 min | 18 min | 20 min | 54 min |
| rank-late (high arrives at 5 min) | 15 / 19 / 15 min | 19 / 10 / 10 min | 19 min | 20 min | 31 min |
| rank-fit (2 × 4.5 GB) | 10 / 10 / 10 min | 10 / 10 / 10 min | 10 min | 20 min | 10 min |

The high job now finishes in its time alone. The low job pays it: it waits frozen and finishes when the two would have finished together, 8 to 9 min later than without ranks. The total time is unchanged. When the jobs fit together, nothing is frozen and both run at once. The critical stall is 25 to 29 s with ranks, against 16 to 22 s without. The sim's invariant "never the oldest running hold" now reads "never the oldest running hold of the highest rank".

(5) **Not in this change.** If a low job holds memory when a high one arrives, the high one is admitted and the guard then freezes the low one (rank-late). But if memory is already short when the high one arrives, the gate holds it until memory recovers. Nothing yet freezes a running low job to make room for a held high one.

Tests: `internal/guard/priority_test.go`, `internal/slots/priority_test.go` (TestGuardPriorityHighGoesAheadOfLowAlways, TestGuardPriorityLowNeverPassesAHighHead, TestVProjectPriorityStarvesNoOne), `internal/engine/sim_test.go` (TestSimGuardPriority, TestSimLoad).
