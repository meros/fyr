# V0.quiet-turns: a measurement gets a few minutes of real calm, and hears whether it was disturbed

→ amends SPEC 7.2 (`hostIdle`), V0.calm-line (the order), V0.86 and V0.146 (the heavy-job queue), V0.sleep-hold (4) (the pool's `Hold`). Second of three parts of #1316; the owner's view follows.

**Situation.** A thread wants to measure a program's speed or record a screen. It waits for a calm computer, is woken, and starts. In the same minute other threads' builds start beside it. The numbers are wrong, nothing says so, and the thread either reports them or waits for hours to try again.

**Rule.**

1. **`{kind: "hostIdle", for: "quiet", minutes: 1 to 10}`** (5 without `minutes`) asks for a quiet turn. It waits for the charger unless `onBattery`, as a start does.
2. **Order.** A quiet counts as having waited an hour longer than it has, so short turns go before starts, and a start that has waited that much longer goes first after all.
3. **The computer clears first.** Running heavy jobs end by themselves; none is killed or frozen. From here on new heavy jobs of other threads wait in the queue they always wait in, with the reason ("… gets the computer quiet next, until 14:10 at the latest"). A clearing begins only when the running jobs should end within 5 min by their learned times, when nothing that goes first waits (a deploy, a job the owner moved first), and when a computer without heavy jobs is calm already. If it is not calm for 30 s within its time, the hold ends, and the next try is 10 min later at the earliest.
4. **The turn.** The thread is woken with the time it has. Other threads' new heavy jobs wait ("… has the computer quiet until 14:05"); its own run. It ends the turn with `watch {remove: <the watch's id>}`. The turn also ends at its limit, when the thread's run and the commands it started in the turn (also those in the background) have ended, and when the thread settles or is put on hold.
5. **The limits.** Clearing and turn together hold jobs for at most 15 min of any hour, whoever asks. That is also the most a merge train waits for it.
6. **What is never held.** The heavy jobs of a thread the owner wrote to in the last 30 min, a job the owner pressed Run now on, Run cards, merges, and Fyr's own deploy. They go at once, and the report names them. Work that is not a heavy job (an agent's turn, an edit) is not held. A command whose pattern was only learned never waits, as before; it shows as a disturbance.
7. **CI on this computer.** A self-hosted runner's jobs are not Fyr's, and holding them could stall a release, so they are never held. A turn does not begin while one makes load, and one that starts during a turn is a disturbance in the report.
8. **The report.** On each tick (10 s) Fyr looks for a heavy job of another thread, heavy work that was not admitted, memory that runs short, the charger pulled or connected (the turn goes on), and other programs: the computer's busy cores less the thread's own, over a quarter of all for two looks in a row. A gap of more than a minute between two looks counts too. The agent hears "stayed calm from … to …", or each disturbance with its time and that the numbers of that time are not a result. It gets this in the reply when it gives the turn back, and in a notice when the turn ended by itself (when its run ended first, only if there was a disturbance). **After a disturbed turn** the thread keeps the place it had in the line when it asks again within 30 min, twice in a row at most, so it neither goes to the back nor loops.
9. **A restart of Fyr.** The turn is on the thread (`quiet`), so it goes on with its old end, and the report says that Fyr could not look the whole time. What was held in the hour before the restart is not remembered.
10. **The agent sees its place.** `fyr_state`, and a watch armed twice, say its number in the line and why it waits ("the quiet time of this hour is used; the next turn is at 15:05"), so it does not give up and measure anyway.
11. **The memory guard is not changed.** It freezes and holds in a quiet turn as at any time.
12. **Less capable hosts.** Where the CPU's busy share or a thread's CPU time cannot be read, the report says that only the agents' heavy jobs were watched. A host with neither a CPU share nor the slowdown probe never gives a turn, as it is never calm. A host with the heavy-job queue off (`slots: 0`) gives turns but holds nothing.
13. **The log** has a line when a clearing begins, when the turn is given (how long it waited and cleared, how many jobs wait), when it ends (how many disturbances), and when it was not given, so the cost to the queue can be read afterwards.

**What it costs the queue.** A turn begins only when no job waits, so it mostly falls where few jobs come. Replayed over a busy host's own queue, a 5 min hold caught less than one job on average and made it wait about half the hold longer.

*Tests:* `internal/calmline` (the order, when a turn may begin, giving up, the share of any hour); `internal/slots` `TestHoldOfSomeLetsTheOthersPass`; `internal/core` `TestQuietWatch`, `TestDisturbedQuietKeepsItsPlace`; `internal/engine` `TestQuietTurn…`, `TestOwnerGoesBeforeTheQuiet`, `TestCalmLineTellsTheAgentItsPlace`.

*Amended by V0.calm-line-view: the owner sees who has the quiet, and can end it.*

*Amended by V0.quiet-leftover-memory: a flagged thread is a disturbance only while it uses the CPU.*
