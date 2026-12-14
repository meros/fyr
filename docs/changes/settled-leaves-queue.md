# V0.settled-leaves-queue: a settled, archived or cold thread leaves the heavy-job queue

→ SPEC V0.86 (the heavy-job queue), V0.queue-in-moving, V0.cold-threads-engine.

A thread that waited in a host's heavy-job queue kept its place after the owner settled it. Its run had ended with the settle, so the job would never run, yet the place held up every thread behind it, and the inbox kept the settled row in Moving without you (a queued thread is shown there wherever its attention puts it). The idle sweep only took the place of a thread that was gone; a cold thread (settled long ago) counted as known, so its place was never taken either.

The tick's sweep now also takes the place of every thread that is settled, archived or cold (`guard.EndedWaiters`, `Engine.unqueueEnded`): out of the pool's queue, the gate's hold and the rerun wait. Nobody is told: the run already ended. A slot such a thread holds still goes back by the idle sweep. Fyr's own tests (priority waiters) are not threads and stay. Unsettled, the thread asks for the job again when its agent runs the command.

`TestEndedWaiters` (guard) and `TestSettledThreadLeavesTheHeavyQueue` (engine) check it.
