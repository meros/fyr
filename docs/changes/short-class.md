# V0.short-class: a command that takes seconds does not wait for a share of the host, and a command teaches its class from its own start to its own end

→ decision 0029 (S2, S3), V0.148, V0.sim-fixes (2), V0.admission-blips (5), V0.job-class-own-calls. SPEC 8.2. *Amended by V0.own-run-peak: the peak is read from the thread's leaves, and a command that waited is measured by itself.* *Amends which jobs ignore the budgets and the backfill cap, and what a finished command teaches.*

(1) **Why.** A job was cheap only when both its shares were at most an eighth of the host. A check of 10 s at 1.3 of 8 cores is over that, so it waited like a build of 10 min at 1.3 cores: for the CPU budget, for the slowdown rule, and behind a head it could pass only when it ended before every holder's expected end. On one host such checks waited minutes to do seconds of work. Nearly all of that waiting was in the pool's queue, not at the memory gate, and a memory budget that had shrunk held jobs about as often as the CPU budget, with a third or more of the memory free. Classes that are plainly light were also learned as heavy: the measures were the thread's hold, which starts and ends at a tick and covers every command in it.

(2) **A short class** (`resource.Learned.Short`) has at least 5 own runs (3), a median wall of at most 30 s, and none of its newest 3 runs over 2 min, so one long run ends it at once. Its memory must be cheap (an eighth of the host). While one of its jobs has run for over 2 min now, the class is not short either.

(3) **The short lane** (`Admission.shortFits`). A short job starts whatever the two budgets and the slowdown say, and backfills past the cap (3 passes, 10 min) without counting as a pass. What still holds it:
- a critical stall, oomd's limit, and short memory with a full swap, as for an instant class;
- memory that is not really free: its peak, and what the lane's running jobs may still grow, must fit the headroom above the reserve;
- the lane: the short jobs that run may ask for half the CPU together, and one always runs. On a thrashing host only one runs.

A short job that does not fit the lane is decided as any other. A low project's short job still never passes a high project's head (V0.guard-priority). A head that has waited 10 min does not count the lane's CPU against itself, so a stream of short jobs cannot keep it out; their memory always counts.

(4) **A command's own run** (`internal/cgroup/ownrun.go`). On a host with the cgroup tree, a foreground heavy command is read when the gate lets it run and when its tool call ends: wall, CPU, CPU stall, and a memory peak reset at its start. Its wait at the gate, the tick and the hold's tail are not in it, and a run no tick saw teaches too. Its hold then teaches nothing. With another heavy command of the thread beside it, its wall is its own and its CPU and memory are only an upper bound: they can lower what the class's own runs taught, never raise it. CPU is spread over at least 5 s, as the sampler would see it. A background command is still measured by its hold, less the up to 2 min the pool keeps a hold after its last work. The reading is the thread's cgroup, so a process that no heavy command started still counts.

(5) **Healing.** The fifth own run replaces the class's demand, peak and walls with the highest of its own runs, once. So a class that learned another job's memory is right again without the owner's Reset. It takes five and not three because a build that fails fast three times is still a build. A later larger own run raises the class at once, as before.

(6) **Words that are no command.** `HEAD` (after `$(git merge-base …)`) and `,1` had been learned as heavy commands. A program with no lowercase letter is now trivial (except `R`): not learned, and dropped at start.

(7) **Measured.** `internal/guard/short_replay_test.go` runs a busy day of eight hours through the real pool, admission and budget controller: nine of ten short jobs waited up to 197 s before and 0 s now, the long jobs' turnaround went from 571 to 572 s, and memory never stalled in either. It fails when a later change loses that. `FYR_REPLAY=<file>` replays a host's own jobs. The replay models CPU sharing and memory room, not swap or reclaim.

Tests: `internal/guard/short_test.go`, `short_replay_test.go`, `internal/slots/short_test.go`, `internal/learn/costs_own_test.go`, `internal/cgroup/ownrun_test.go`, `internal/heavy/leftover_word_test.go`.
