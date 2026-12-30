# V0.budget-in-store: the learned budget of heavy jobs is kept in fyrd's store beside the guard's other state, not in a file of its own

→ V0.budget-restart (2), V0.guard-finish (1), #626. *Amends V0.budget-restart (2): where the budget is kept, not when or for how long.*

No rule change. Fyr admits, freezes and says the same as before.

(1) **One place.** `guard.AIMD` writes its budget through `guard.KV` under the key `engine.slotBudget`, in the store that already keeps the guard's kills, reruns and told holds. When it writes (each move, and at least every 5 minutes) and how old a kept budget may be (30 minutes) are unchanged.

(2) **An update keeps the budget.** At its start fyrd also reads `slot-budget.json`, the file the builds before wrote, and takes the newer of the two. It never writes or removes the file.

(3) **A rollback.** The build before reads `slot-budget.json` as this build found it. The file was at most 5 minutes old at the update, so a rollback within 10 minutes takes the budget from just before the update, and one after 30 minutes starts at the full budget, as after any long stop. What this build learned in between is lost. Updated again, fyrd takes the newer of the file and the store, so what the build before learned counts.

Tests: `internal/guard/aimd_keep_test.go` (the restart tests on the store, and `TestBudgetTakenOverFromTheOldFile`: the update, the file left as it was, the rollback and the update after it); the load simulation (`restart-frozen` restarts fyrd on the store).
