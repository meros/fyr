# V0.queue-fast-fair: heavy jobs are booked at what they typically need, short and long-waiting ones go first, projects share the host, and nothing new starts while the owner's programs wait for the disk

→ SPEC 8.2, 8.3. Amends decision 0029 (S3 the class's memory need, S4 the budget's step), V0.admission-blips (3), V0.heavy-hold-in-call (4), the order of V0.project-priority and V0.guard-priority.

**Why.** The situation: many threads on one laptop, each running builds and tests, and the owner working beside them. One host's log over a week, with 5 to 9 busy threads:

- **Jobs waited on an idle host.** Each time the budget grew because a job waited, the median host had 74 to 77 % of the agents' memory free and ran new jobs at 1.0 to 1.1× the idle time, with 4 jobs waiting. About 5 000 calls were held because "the host had no room".
- **The booked need was the worst run ever, with the page cache.** A test class stood at 9.8 GB. Its last 41 runs peaked at 2.2 GB in the median and 7.1 GB at the 90th percentile, cache included. `memory.high` counts cache, a compiler fills it, and each hit raised the class by a fifth.
- **The budget caught up slowly.** One step of 12.5 % every 30 s, and none for 60 s after an admission.
- **349 calls in four days waited 10 min and were then refused:** 59 hours of waiting that ran nothing and cost each agent a turn and a second ask.
- **The queue was first come, first served** within a project priority, so a 20 s check waited for a 10 min suite, and a project with one thread waited behind all threads of another.
- **The owner's programs had no say at the disk.** The CPU weights protect them, but nothing does at the disk: a browser waited for it 22 % of a minute while builds ran. A saturated disk also leaves the CPU idle, which read as room for one more job.

1. **The typical need.** A class keeps the working-set peaks of its last ten own runs. Admission counts their 80th percentile once three are known, and never more than the learned peak. The kernel keeps no peak without the cache, so a run's is the highest working set read at the ticks plus what `memory.peak` rose above the highest reading. A run too short for two readings counts its whole peak. The learned peak itself is unchanged and still sizes `memory.high`: a limit from the working set would throttle on the cache. A limit hit raises only that peak; a kill for memory raises both. What a running job has grown is read as working set too.
2. **A frozen job counts no CPU** until its thaw. Its memory stays booked.
3. **The order** (`internal/slots/order.go`). Fyr's own tests; the owner's order (Reorder, Run now), which a later job of a higher project priority than all of it still passes; the project's priority, one step higher after 20 min of waiting (low never reaches high); within a step, whoever has waited 20 min, oldest first; then the response ratio, (waited + typical run) / typical run, over one more than the jobs the project's other threads run now. The typical run is the class's median wall, counted as 15 s to 10 min, and 3 min when unknown. The backfill rules and their caps are unchanged.
4. **The budget on a calm host.** Roomy (V0.admission-blips), no stall, new jobs under 1.2× slower, the disk calm: a step is 0.25, every 10 s, from 20 s after the last admission. Everywhere else the steps are as before, and so are the cuts. The live memory check (the headroom less what running jobs may still grow) is unchanged and holds under any budget.
5. **The disk.** fyrd reads `io.pressure` (some, avg10) of the owner's own apps (`app.slice` of the user's systemd, else `user.slice`). From 10 % no budget grows. From 25 % a new job that is not cheap waits beside a running one, with the reason in words. One job always runs. A host without those cgroups reads nothing and behaves as before. The host's load shows it as "Disk", on desktop and phone (one component).
6. **The wait inside the call is up to 55 min** (the CLI's hook timeout is 3600 s). The owner's message and Stop end it at once, as before.

Nothing here appears by itself, takes the focus or opens anything. The queue's rows may change place as they wait, as they did when a job was admitted.

**Simulated** (`TestSimBusyEveningWaits`: nine threads, seven in one project, 54 jobs, on the model of `internal/engine/sim_test.go`; the model has no disk):

| | jobs done | time for all | mean wait | the small project's | longest | freezes | killed |
|---|---|---|---|---|---|---|---|
| before | 49 of 54 | 68 min (limit) | 5 min 24 s | 5 min 49 s | 14 min 20 s | 7 | 4 |
| now | 54 of 54 | 44 min | 1 min 24 s | 1 min 21 s | 11 min 50 s | 0 | 0 |
| no Fyr | 54 of 54 | 58 min | none | none | none | – | – |

Not yet measured on a real host. The disk part is not in the model.

*Tests:* `internal/slots/order_test.go`, `internal/guard/fast_test.go`, `internal/learn/works_test.go`, `internal/jobs/worked_test.go`, `internal/engine/sim_busy_test.go`, `internal/cgroup/desktop_test.go`.
