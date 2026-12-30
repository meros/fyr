# V0.calm-line: work that starts on an idle computer waits in one line, for the charger and under one limit

→ amends SPEC 7.2 (`hostIdle`) and V0.watch-host-idle. First of three parts of #1316; quiet turns and the owner's view follow.

**Situation.** Two threads each lead a loop of the kind "when the computer has nothing to do, start the next piece of work". Neither knows of the other, so each keeps a limit of its own in its note, and the limits add up. Each note also begins with a check of the power: on battery, start nothing and wait again. Every such miss is an agent's turn spent on reading one file. And a wait that did not come up said nowhere why.

**Rule.**

1. **`{kind: "hostIdle", for: "start"}`** says the thread begins work that makes load. `ms` is optional with it (90 s). A `hostIdle` watch without `for` works as before, whatever the power and however many starts run.
2. **The charger.** A start is not granted while the computer runs on battery, unless the watch has `onBattery: true`. Linux reads `/sys/class/power_supply` (a peripheral's battery does not count; any charger online, USB included, is power), macOS `pmset -g batt`. A host without a battery, or one that cannot say, counts as plugged in. A start that has begun goes on when the charger is pulled.
3. **One limit for the host.** At most two starts run at once, whichever threads they come from. A start runs while its thread, or a thread it started since (at any depth), has a live run, is starting, or has a background job. A thread that waits, for CI or for the owner, makes no load and does not count. A start counts for its first 2 min before any run is seen, and for 2 h at the most, so work that never ends cannot stop the line. The grants are kept on the thread (`hostCalm.starts`), so the count survives a restart. Fyr cannot tell a thread that the start itself led to from one its lead began for another reason (an ask of the owner, say) in those 2 h, so both count while they work: the limit is for the load, and too few starts cost less than too many.
4. **The order** is the longest wait first. An entry that waits for something of its own (the charger, the limit) holds nobody behind it. The rule is `internal/calmline`, pure, and gives each entry's reason for waiting; the log has one line when a reason changes.
5. **Settled threads and threads on hold are not in the line.** A grant to one would wake nobody and cost the others a spell and the 3 min gap.
6. **A host that cannot be measured.** As before: with neither a CPU share nor the slowdown probe it is never calm and wakes nobody; where a signal is missing (PSI on macOS) the others decide.
7. **The agent is told** in the watch tool and in its instructions to check neither the load nor the power itself.

*Tests:* `internal/calmline`; `internal/core` `TestStartWatch`; `internal/engine` `TestStartWaitsForTheCharger`, `TestStartsRunning`; `internal/machine` `TestLinuxPlugged`.

*Amended by V0.quiet-turns: a second kind, `for: "quiet"`, goes before the starts and holds other threads' new heavy jobs.*

*Amended by V0.calm-line-view: the owner sees the line, and an entry they moved goes first.*
