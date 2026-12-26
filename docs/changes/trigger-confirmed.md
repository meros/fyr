# V0.trigger-confirmed: on a host with half its memory free, a PSI trigger holds and freezes heavy jobs only when avg10 shows a stall too

→ SPEC 8.3 (when memory is short). Amends V0.freeze-fast-class-name (3), V0.admission-blips (2) and V0.guard-wake (4).

**Why.** V0.freeze-fast-class-name made each firing of the PSI trigger (200 ms of full stall in 2 s) a critical stall for 20 s, whatever the headroom. Reading files back into the page cache is a memory stall to the kernel, and compiling and linking do that all the time. V0.admission-blips saw the same on another host and kept a blip from cutting the memory budget; the hold on new jobs and the freeze were left as they were.

On an 8-thread laptop that ran 4 to 8 agent threads for 5.5 days, the guard log had:

- 1 248 "memory short" episodes, 1 154 of them from the trigger alone with at least 40 % headroom. Each held every new heavy command.
- 498 frozen jobs. The headroom was at least 30 % at every one, 73 % at the median. 473 came from the trigger alone with at least 40 % headroom. A freeze lasted 1 to 3 min at the median of a day, 10 min at worst.
- 320 GiB of frozen work moved to swap. A thaw reads it back, which is a stall of its own: a trigger was twice as likely in the minute after a thaw as in any other minute, and 29 % of the freezes came within 2 min after a thaw.

In the last 9 hours of it the agents' full stall was 71 s in all, against 51 min of frozen jobs.

1. **A trigger needs avg10 on a roomy host.** A host is roomy as in V0.admission-blips (2): headroom at least 50 % and above the reserve, the host's stall not critical, the swap not full, oomd's limit not near. There a fresh trigger counts as critical only while the agents' or the host's avg10 reads elevated (5 %) or worse, or the agents' avg10 cannot be read. `Signals.Fresh` decides it, so admission, the gate, the guard and the budget agree.
2. **A stall that goes on is still caught fast.** The guard reads again every 10 s and the trigger stays fresh for 20 s, so a trigger that avg10 confirms by then counts from that read. The freeze of 20 November had avg10 at elevated when the trigger fired, so it counts at once, as before.
3. **Unchanged:** a host that is not roomy (the trigger alone counts), avg10 at critical, the headroom under the reserve, and the rules near oomd's limit.

**Replayed** over the same log with the rule applied to the unit's avg10 on the guard's own lines (the agents' avg10 is not logged): about 140 of the 1 154 episodes and 38 of the 473 freezes stay. The guard logs only some reads, so a few more may stay.

*Tests:* `internal/guard/resource/fresh_test.go`; the timeline of 20 November stays in `internal/engine/freezefast_test.go`.

*Amended by V0.no-freeze-with-room: a stall that counts on a roomy host freezes nothing while the owner's programs do not wait for memory.*
