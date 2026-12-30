# V0.parent-memory-limit: the agents' memory capacity follows a smaller memory.high on a parent cgroup, and the free room counts the parent's other work

→ V0.142 (1) and (4), V0.cache-reclaim, decision 0036 (C). *Amends V0.142 (1): the memory of the capacity; and (4): the headroom while a parent's limit binds.* SPEC 8.2.

A host may put other heavy work beside the agents under one parent: for example nix-daemon's builds in `fyr-batch.slice`, a sibling of `fyr-agents.slice` under `fyr.slice`. A root service then writes the parent's `memory.high` by the owner's presence: about 16 GB while the screen is in use, about 22 GB while it is locked, stepping down after a wake. Fyr read only `fyr-agents.slice/memory.high` (18 GB on such a host). While the parent held 16 GB and builds used 10 GB of it, the guard still saw most of 18 GB free and started two 10 GB jobs where one fits.

(1) **The effective limit.** `cgroup.(*Tree).MemoryLimit` is the agents' own `memory.high` (else `memory.max`), or the `memory.high` of a parent below the cgroupfs mount when that is smaller; on a tie the agents' own binds. It is read on each call, so a limit that changes on lock and unlock is followed at the next sample (5 s). `max`, or no file, sets nothing, so a host without such a parent sees no change.

(2) **Capacity.** `Capacity()` takes that limit as the memory capacity. Admission, the guard's headroom and memory state, the threads' shares (`memoryBudget`) and `GET /api/load`'s `capacity.memory` all read it.

(3) **Free room.** While a parent's limit binds, the headroom is the smaller of the agents' own (as before, against the effective limit) and the parent's limit less the parent's working set (`memory.current` less `inactive_file`), which holds the builds beside the agents. A job's `memory.high` is sized from the same limit, with the parent's `memory.current` as the use.

(4) **Cache reclaim.** The agents' page cache is dropped once the parent's `memory.current` passes 90 % of the parent's limit, down to 80 %. Fyr drops only the agents' cache; the parent and its other children stay root's.

(5) **Not done.** Fyr never writes the parent or a sibling, and freezes nothing outside the agents' slice. The swap cap and the oomd rule stay the agents' own.

**What the owner sees.** In the load view (desktop and phone, one component) the Memory line reads "40 % free of 16 GB" while the screen is in use and moves to "of 18 GB" when the parent's limit rises above the agents' own (locked). The free share drops when builds beside the agents grow, even though no agent's row grew: the room is shared. A heavy command then waits with "memory: 12 % free", as for any short memory. The Agents line still shows the agents' own use. No new control or text. Nothing appears by itself beyond the figures the view already refreshes, so nothing changes while the owner types.

Tests: `TestParentLimitBindsWhenSmallerAndIsReadLive`, `TestParentLimitWithoutAnyLimitKeepsTheRAMShare`, `TestParentLimitJobBudgetCountsTheSiblings`, `TestParentLimitCacheReclaimFollowsIt`, `TestParentLimitSetupReadsUpToTheMount` (internal/cgroup); `TestParentLimitHeadroomCountsTheSiblings` (internal/hostload).
