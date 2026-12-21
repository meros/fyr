# V0.guard-refreeze: a job the guard thawed is frozen again when memory stalls again, and its memory is read before the freeze

→ V0.151 (2), decisions 0029 and 0036 (E3), V0.guard-wake, V0.guard-swap, V0.freeze-cycle-cap, V0.load-sim. *Amends V0.151 (2) ("each hold at most once").*

(1) **What happened.** In the load sim's `background` scenario (two background `make check` jobs learned at 1.5 GB that grow to 7 GB each, in a 12 GB budget), the guard froze one job, thawed it 53 s later by the wake rule, and then did nothing for 60 minutes. For that hour both jobs ran at 7 GB with the agents' stall critical and the headroom at 0 %. Memory stayed short the whole time and both holds stayed, but the guard had nothing it could freeze. It ran 65 min with 3590 s of critical stall, against 68 min with no Fyr. Two faults caused it:
- *A hold was frozen once.* `freezeVictim` skipped a hold in `FrozeHolds` (V0.151: "each hold at most once"). The other job was the oldest hold, which is never frozen. So after the first thaw no job could be frozen until a hold ended.
- *The memory at the freeze was read after the freeze.* `JobGroups.Freeze` reclaims the frozen pages to swap (V0.guard-swap) before it returns, and the engine read `SlotMem` after it. A job with 2.7 GB in RAM read 0.4 GB. The wake rule then found "agents=5.4 GB + its 0.4 GB < cap=6.5 GB" and thawed it into the growth that had caused the stall.

(2) **The rule.** `applyGuard` reads the thread's memory before `SlotFreeze` and answers that (`Frozen.Mem`), the way undeclared work already did. `freezeVictim` no longer skips a hold it froze before. V0.freeze-cycle-cap (at most `MaxThawsPerHour` thaws of one thread an hour) already stops a job from flapping, so the once-per-hold rule is not needed. `State.FrozeHolds` now counts each hold's freezes (`FrozeHold{Since, N}`), and `guard: froze job` logs `freeze=n/3` (it used to log `1/1`).

(3) **The sim.** `go test ./internal/engine/ -run TestSimLoad -v`, before → after (time with Fyr, freezes, seconds of critical stall):

| scenario | before | after | no Fyr |
|---|---|---|---|
| background | 65 min, 1, 3590 s | 24 min, 2, 12 s | 68 min, 3887 s |
| two-growers | 50 min, 1, 2780 s | 19 min, 1, 14 s | 54 min, 3095 s |
| file-cache | 36 min, 1, 1967 s | 14 min, 1, 25 s | 41 min, 2339 s |
| restart-frozen | 45 min, 2, 2358 s | 43 min, 1, 2135 s | 54 min, 3095 s |
| desktop+40% | 15 min, 2, 19 s | 18 min, 5, 27 s | 29 min, 1222 s |

The other rows are unchanged, apart from a minute in `concurrent-8-old` and `incident-retry-class`. No new violations.

(4) **What it costs.** In `desktop+40%` the desktop keeps memory full for 20 min, and two jobs now take turns: a wake reads the job's pages back, the stall goes critical, and that job is frozen again, up to the cycle cap. That costs 3 min and 8 s of stall more than leaving one job frozen. A grace period after a thaw (no refreeze for `AddFreezeAfter`) was tried: it made `desktop+40%` worse (44 s of stall), so it was left out.

Tests: `internal/guard/tick_test.go` (TestTickFreezesAThawedHoldAgain), `internal/engine/refreeze_test.go` (TestGuardFreezeRecordsTheMemoryBeforeTheFreeze), `internal/engine/sim_test.go` (TestSimLoad).
