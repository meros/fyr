# V0.oomd-oldest: past oomd's limit the guard ends the oldest heavy job too when it is the only one, so oomd does not kill its thread's agent

→ V0.oomd-frozen-work, V0.load-sim, decisions 0029 and 0036. *Amends V0.oomd-frozen-work (never the oldest).*

(1) **What happened.** On a laptop host one thread's pre-push check grew to 7.8 GB, from a class nothing had been learned of. After 6 GB it hit its job limit, and the limit was raised twice. The agents' memory stall went over oomd's limit (85 %) and stayed there. For 23 s the guard logged "over oomd's limit … and no heavy work to end but the oldest". It was the only heavy work, so it was the oldest, and V0.oomd-frozen-work never ends the oldest. systemd-oomd then killed that thread's scope, agent and all.

(2) **The rule.** Once the stall has stayed over oomd's limit for `OomdEndAfter`, the guard still ends the frozen work that holds most, else the running heavy work that holds most other than the oldest. If none is left, it now ends the oldest's heavy work, unless it is a service. "One always runs" keeps the oldest from being frozen. But oomd takes the work either way, and when Fyr ends only the job, the agent lives on, is told, and can run it again. Its hold goes back, as for any job ended before oomd, so its rerun waits for admission. The log line with nothing to end now reads "no heavy work to end".

(3) **The simulation.** A new invariant, `oomd-own-work`, fails a run where oomd kills a thread whose own heavy work ran unfrozen. The old `oomd-kill` invariant only counted a kill when another thread's work could have been frozen. A new scenario, `oomd-oldest`, models the incident: a 14 GB check of an unknown class beside four idle agents, with 2 GB of swap. Before: oomd kills the thread with its agent (`oomd-own-work`). Now: the guard ends the job and oomd kills nothing.

(4) **Never interrupt the owner.** Nothing new reaches the owner's screen. The thread gets the same notice as any job ended before oomd.

Tests: `internal/guard/endoomd_test.go` (TestEndBeforeOomdEndsTheOldestWhenItIsAllThereIs); `internal/engine/sim_test.go` (TestSimLoad, `oomd-oldest`).
