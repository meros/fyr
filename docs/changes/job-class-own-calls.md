# V0.job-class-own-calls: a job record belongs to the command that kept the hold, not the newest command in it, and a mis-learned tiny helper recovers by its own runs

→ V0.142 (5), V0.instant-gate-hold, V0.admission-blips (5). *Amends the class of a job record (`cgroup.Jobs`, V0.142 (5): "the newest heavy command seen in the hold") and tiny memory (`resource.Learned.TinyMemory`).*

(1) **What happened.** In the 22 h after V0.instant-gate-hold went live, the memory gate still held tiny CLI helpers 14 times while memory was short (13 on a review-marking helper of about 1 s and 30 MB, 1 on a board-status helper). Their `slot-costs` entries carried 4.3 GB peaks and 380 s walls over 19 runs, and 4.5 GB and 350 s over 7, so `Learned.TinyMemory` was false and the gate held them as heavy.

(2) **The cause.** A thread's hold is measured from its whole cgroup, and every heavy command the thread ran renamed the hold (`Jobs.Saw` set `h.class`). A background job kept the hold after the helper's tool call ended (`heavyBg`: only its CPU says when it ends), so when an agent ran the 1 s helper beside a 380 s background job, the hold was recorded under the helper's class with the background job's wall and memory. The peak decays by 0.9 a run, so the helper's own runs took about 18 runs to undo one such record.

(3) **The class of a hold.** Jobs keeps the heavy commands each hold ran (`SawCall`: the tool call, its class, whether it is background or detached) and when each foreground call ended (`CallDone`, also for a call the gate denied). A hold's class is the oldest command that may still run (a background or detached one, one with no tool call such as a late admission, or an open call), else the finished command that ran longest. A short foreground helper beside a longer job is never the class of the job's hold; the job's class learns its own run. Commands seen before the grant join the hold the grant makes, unless they ended before it. The live class (`Live`, `ClassOf`, job sizing) follows the same rule.

(4) **Recovery by its own runs.** `resource.Learned` counts the newest instant runs in a row (`streak`: wall at most `InstantWall`, 10 s) and the highest peak among them (`streakPeak`); a longer run resets both. A class whose last `LearnRuns` (3) runs in a row were instant with peaks at most `MinShare` (2 %) of the host proves tiny memory, so a class mis-learned before this change stops being held at the gate after three of its own runs, without the owner's reset. A real heavy class keeps its holds: one quick cached run does not make it tiny, and its next long run ends the streak.

(5) **Not changed.** The gate's holds for classes that are not tiny, recovery pacing, and the thread-cgroup measurement itself: a hold that only the helper runs is still measured from the thread's cgroup, from its grant, so only memory a sibling adds during those seconds can be counted.

Tests: `internal/cgroup/own_calls_test.go`.
