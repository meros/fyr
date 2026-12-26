# V0.no-freeze-with-room: with half the memory free, a running job is frozen only when the owner's own programs wait for memory

→ SPEC 8.3 (when memory is short). Amends V0.trigger-confirmed (1).

**Why.** The situation: the owner works beside agents that build and test, and jobs stop for a minute though the host has room. After V0.trigger-confirmed five freezes were left in the first eight hours, all with 72 to 85 % of the agents' memory free. This rule would have spared four of them; in the fifth the whole host's stall read critical. In one of the four the job only wrote files: they fill the page cache, the kernel reclaims it, and that is a memory stall of the job's own. avg10 confirmed the trigger, as the rule asks.

A freeze exists to give memory back to those who need it. With half free nobody lacks it, except in the case of 20 November, when the desktop itself froze with 64 % headroom. The agents' stall cannot tell the two apart. The desktop's can: in 19 hours with the agents at work, the users' sessions waited 25 s for memory in all.

1. **The desktop's wait for memory is read:** `memory.pressure` (some, avg10) of `user.slice`, which holds the compositor and the apps and none of Fyr's agents. The guard's log line shows it as `desk_mem=`.
2. **On a roomy host (as in V0.trigger-confirmed) nothing new is frozen while it is under 2 %.** The log says so once. New heavy commands still wait while the stall lasts, and the guard looks again every 10 s, so a desktop that starts to wait gets its freeze then.
3. **Unchanged:** less than half free, the whole host's stall at critical, the swap full, oomd's limit near, and a host where the desktop's wait cannot be read (a server without sessions, macOS).

*Tests:* `internal/guard/tick_room_test.go`; the timeline of 20 November stays in `internal/engine/freezefast_test.go`.
