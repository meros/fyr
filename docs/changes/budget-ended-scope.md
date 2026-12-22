# V0.budget-ended-scope: every new scope of a thread gets its memory limit, and a scope that ended is left alone

→ amends V0.thread-share (2) and (6), V0.job-limits (the `cli/` leaf). No rule change.

(1) **What was seen.** On one host `guard: budget could not limit thread=…: Unit … not found` came at each sampler tick for most of a day, across restarts of fyrd. The thread's scope had ended, systemd no longer knew the unit, and its cgroup directory was still there with an empty `cli/` in it.

(2) **Why the directory stayed.** When a scope's last process ends, systemd removes its cgroups, `cli/` first, and forgets the unit. The sampler's `SplitThreads` made `cli/` in every scope directory it found, also in one that was going. A `cli/` made during systemd's last pass keeps the directory for good: systemd is done with the unit, and fyrd cannot remove the directory because the slice is root's. Reproduced with scopes of the user manager and a loop that makes `cli/` while the scope ends: the directory stays, `populated 0`, and `set-property` says the unit is not found. Now `cli/` is made in a scope only while a process sits in the scope's own cgroup, which is the one case that needs it.

(3) **No process ran without a limit because of it.** The directory was empty the whole time, and the thread's later processes ran in a scope beside it (`.1`), whose limits took.

(4) **A gap found beside it.** The budget remembered the limit it last wrote per thread, not per cgroup. A new scope starts with no limit, but when the share was what the thread's last scope had, fyrd took it as set and wrote nothing: the new scope ran without a limit of its own until the share changed. That could happen beside a leftover directory, and when a thread's process ended and started again between two ticks. A `memory.max` cap was carried over the same way. The memory is now tied to the cgroup itself (`os.SameFile`), so a new one is read and written afresh.

(5) **An empty cgroup is not limited.** One whose `cgroup.events` says `populated 0` gets no write and does not divide the share. If its thread holds a slot it still counts as active, since its next scope is on its way.

(6) **The log.** A write that fails is tried again at each tick and logged once per cgroup, until it takes or fails in another way.

(7) **Not done.** A leftover directory from before this change stays until the host restarts; it costs nothing. There is no second way to limit a scope that has processes and no unit: that was not seen, and such a failure is still logged.

Tests: `internal/cgroup/endedscope_test.go`.
