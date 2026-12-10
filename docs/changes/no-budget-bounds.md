# V0.no-budget-bounds: the agents' memory bounds hold when the slice's limit is lifted

→ amends V0.thread-share (the share and the cap while the swap is full), V0.job-limits and V0.joblimit-slice (a job's budget), V0.agents-budget-share (the start line). Decision 0036. Part 1 of #967; part 2 (whether the agent CLI survives a job's OOM) is the decision in #970.

(1) **The cause.** On one host the agents' slice had `MemoryHigh=infinity` and `MemoryMax=infinity` set at runtime (`systemctl set-property --runtime`, a drop-in in `/run`), a day after two memcg OOMs at the slice's limit. fyrd read the agents' budget from `memory.high`, else `memory.max`, and took 0 as "no budget". With 0:

- the thread share was off (`ThreadShare(0, n)` is 0), so no thread had a `memory.high`, and the cap of V0.thread-share (a thread over its share while the swap is full gets a `memory.max` where it stands) never came, because no thread was ever over a share;
- the swap valve of V0.job-limits still lifted every job's `memory.high` while the agents' swap (still capped by `MemorySwapMax`) was full: `why=swap-full`, and `why=no-budget` for undeclared work.

The valve is only safe because the thread cap bounds what it lifts. With both gone, the agents grew to about 80 % of the host's RAM while their swap was full, and their anonymous memory could not go to swap, so the host could not reclaim it. systemd-oomd killed the owner's desktop app and two other user apps for the pressure on `user.slice`. Then the kernel's global OOM killer picked agent processes (`oom_score_adj` 500), and `memory.oom.group=1` on each victim's thread scope ended those threads, their CLIs included. That happened 4 times in a day, ending 5 runs. The guard's capacity already fell back to `MemoryShare` (80 %) of the RAM, so it froze and held work against that figure, but freezing frees nothing while the swap is full.

(2) **The fix.** Every bound fyrd sizes from the agents' budget uses the same budget as the guard's capacity: `memory.high`, else `memory.max`, else `MemoryShare` of `MemTotal`. The thread share, its cap while the swap is full, and a job's limits (unknown class, prior) are sized from it. A runaway thread is capped where it stands, and its OOM is its own scope's, not the host's.

(3) **Seen.** fyrd's start line says when the agents have no memory limit and what it sizes their bounds from instead: `…; no memory limit on the agents: fyrd sizes their bounds from 80% of the RAM (N GiB)`.

Tests: `TestNoBudgetBounds*` in `internal/cgroup`.
