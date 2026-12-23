# V0.guard-wake-working-set: the memory guard wakes a frozen job by the working set, so page cache the kernel can drop no longer keeps it frozen

→ SPEC 8.3 (the guard's wake), decision 0036 E3, V0.guard-mechanism (5).

**Why.** A frozen job wakes when the agents' memory, less the frozen thread's own, plus the job's memory at its freeze, is under the cap: the agents' memory when the stall first went critical in the episode. Both were `memory.current` of the agents' slice, page cache included. Cache that built up after the freeze counted against the wake, though the kernel drops inactive cache at no cost. On a host a job stayed frozen for 4 min 38 s with "agents=9.1..11.2 GB + its 0.9 GB >= cap=8.3 GB", while the slice held 0.9 GB of anonymous memory and 5.0 GB of inactive file cache, 4.6 GB of that in the scope of one idle thread. It woke only because no other heavy work ran.

1. **The agents' working set.** The host reads the agents' `memory.stat` `inactive_file` beside `memory.current`; the guard's signal `AgentsMem` is `memory.current` less `inactive_file` (on a host without cgroups, the sum of the process trees, as before). The load's `agents.memory` stays the raw reading.
2. **The thread's working set.** What the guard reads as a thread's memory (the job's memory at its freeze, and what of the agents' memory is the frozen thread's own) is its cgroups' `memory.current` less their `inactive_file`, the measure the undeclared-work detector already reads.
3. **One measure on both sides.** The cap is learned from the same working set, so neither the cap nor what must fit under it carries cache. The rule itself (decision 0036 E3) is unchanged.
4. **Not in this change:** reclaiming the cache (`memory.reclaim`, as `internal/cgroup`'s cache reclaim does near `memory.high`) when a wake is refused; it writes to the kernel on the guard's tick and needs its own rate limit. The freeze decision still reads the stall and the headroom as before (V0.guard-mechanism (5)).

*Tests:* `internal/hostload` (`TestGuardSignalsReadWorkingSet`).
