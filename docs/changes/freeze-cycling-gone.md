# V0.freeze-cycling-gone: the freeze-cycling invariant does not count a thaw of work that ended while frozen

→ decisions 0029, 0032 and 0036; V0.load-invariants, V0.freeze-cycle-cap, V0.thaw-cap-oomd.

(1) **What happened.** On 30 Nov a thread was thawed 4 times within an hour and `freeze-cycling` fired. The guard had logged "not freezing … letting it run" twice, then, near oomd's limit (unit_full 77 % of 85 %), the cap yielded (V0.thaw-cap-oomd) and it froze the thread's `yarn lint` for the fourth time, as designed. That freeze ended 3 min later with "thawed … reason=its processes are gone": the command had finished while frozen. That fourth thaw broke the invariant.

(2) **The rule.** The invariant exists to catch flapping, a thaw that costs a swap-in and is followed by another freeze. A thaw because the processes are gone (`gone`) or the episode or hold ended (`ended`) frees nothing and cycles nothing, so `invEvent` no longer counts it. The guard's own cap (`MaxThawsPerHour`) still counts every thaw, as V0.thaw-cap-oomd (4) decided: the guard stays at least as strict as the invariant, and its behaviour is unchanged.

Tests: `internal/engine/invariants_test.go` (TestInvariantFreezeCyclingNotForGoneOrEnded, beside TestInvariantFreezeCyclingFourThawsInAnHour).
