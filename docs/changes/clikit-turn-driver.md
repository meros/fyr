# V0.clikit-turn-driver: agy and pi share one turn driver

No rule change.

Claude Code queues, steers and reattaches messages itself; agy and pi do not, so their adapters gave them that queue on Fyr's side, each with its own copy of the state: a running flag (agy: three, for a prompted, a self-started and a reattached turn), the messages the turn took, the steers not yet read and Fyr's queue.

1. **`clikit.Turns`** holds that state and its transitions: who began the running turn (`NoTurn`, `Prompted`, `SelfStarted`, `Reattached`), where a message goes (`Route`: start, queue or steer; never a steer past a queued message or as a /command), a steer that takes over a turn the CLI began (`Steer` reports it), a refused steer that goes again first (`Unsteer`, `Requeue`), the end of a turn with the messages it completes (`End`), the next queued message (`Next`), and the restore after a restart (`Reattach`).
2. **The adapters keep their I/O and their locks.** agy's lock order (promptMu, emitMu, mu) and pi's (emitMu, mu) are unchanged; each calls the driver under its own mutex. What each emits, and when, is as before.
3. `TurnQueue` is now internal to the driver.

*Tests:* `internal/cli/clikit` `TestTurnsScripted` (scripted sessions: start, queue, steer, /command, self-started and reattached turns, a refused steer, a cancel), `TestTurnsBusyAndUnsteer`; the agycli and picli suites, unchanged but for one field read in `TestSteerWriteErrorRollsBack`.
