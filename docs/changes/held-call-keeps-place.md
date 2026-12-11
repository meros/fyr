# V0.held-call-keeps-place: a held heavy call keeps its place when its thread's admission goes

→ V0.heavy-hold-in-call, V0.admission-tidy, V0.209. *Amends V0.209's idle sweep (it gives back the admission, not the place in the queue) and V0.heavy-hold-in-call's cap (a refusal that says the place is kept is true).* Closes #994.

(1) **What happened.** A thread held an admission for a job that had gone quiet, and a new heavy command of it was held in its tool call, waiting in the pool's queue to grow. Two minutes later the idle sweep gave back the admission through the pool's `Release`, which also takes the owner's place in the queue. The held call then waited nowhere: no grant or release could name it. At the 10 min cap it was refused "with its place kept", and nothing woke the thread for 74 min, until the owner asked. The log shows it as `slots: left the queue` with no `admitted`, two minutes after `held in call`.

(2) **The sweep gives back only the admission.** `dropSlot` (the sweep, the guard's release of a killed job's hold, a run's end) takes the hold with `Take` and keeps a place the thread has in the queue, as `HeavyDone` already does; the place becomes an ordinary wait for the whole need. A thread that no longer exists still leaves the queue too.

(3) **The cap's promise holds.** At the cap, a call that waits neither in the pool's queue nor at the gate asks the gate once more before it is refused: it is admitted and runs, or it is queued again, so its turn wakes the thread exactly once (the owed wake of V0.heavy-hold-in-call) and the row shows it waiting. No thread is woken at once on a recovery: the wake comes from the pool's grant or the gate's paced release, as before.

Tests: `TestHeldCallKeepsItsPlaceWhenTheSweepGivesBackItsAdmission`, `TestHoldCapRefusalReallyKeepsThePlace` (`internal/engine/held_place_test.go`).
