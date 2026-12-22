# V0.own-run-peak: a command's own run reads its real memory peak, and a command that waited is measured by itself

→ V0.short-class (4), (5). No rule change.

(1) **Why.** Four hours after V0.short-class went live on one host, no class was short yet. Few runs were part of it, and two faults the rest; the first also taught classes too little memory:
- *The peak was never read.* An own run reset `memory.peak` on the thread's cgroup. A thread is a systemd scope there, and that file is root's, so the reset failed and the run learned only what it still held at its end: 0 MB where the hold measured 873 MB. Five such runs replace what the class knew, so a large job could read as a small one.
- *A queued command was lost.* A command that waits at the gate counted as running in its thread's hold. It named the hold, learned the run of the command that did run, and went with the hold when that ended, so its own run was never measured. A grow's grant, which replaces the hold, lost the running command the same way.

(2) **The peak is the leaves'.** `cli/` and `job/` belong to Fyr. The command starts in `cli/` and is moved to `job/`, so the run's peak is the growth of `cli/` plus that of `job/`. The two need not peak at once, so this is an upper bound, the safe side. A thread without `cli/` gives no peak, and its run is then no own run.

(3) **A waiting command runs nothing.** It is never the class of a hold, and it goes over to the thread's next hold. So does the running command when a grow's grant replaces its hold. The replaced hold teaches nothing.

(4) **Own runs are counted anew.** The runs counted with the wrong peak are dropped (the stored fields have new names), so no class is short on them. A class that had already replaced its peak keeps it until a larger run raises it, at once.

Tests: `internal/jobs/ownrun_test.go`.
