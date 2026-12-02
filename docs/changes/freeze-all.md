# V0.freeze-all: one press freezes all work on a host (its agents, their jobs and Fyr's own automation) until the owner unfreezes it

→ V0.153 (the wait for the machine), V0.164 section 7 and decision 0029 S5 (the guard's own freezes), V0.111 (auto-deploy), V0.102 (auto-merge), V0.merge-train, V0.195 (the quiet check). *Adds a host command and a host state; amends none of them.*

(1) **Why.** The owner sometimes needs the machine back at once: for a call, a build of their own, a game. Until now the only way was to stop the Fyr service, which ends every agent process. Each process then has to resume, and the owner loses the view of the threads. The memory guard freezes one thread's job at a time, and only under memory pressure.

(2) **The press.** Settings → Automation → *Freeze all work* (asked once in place, with no dialog) sends the owner command `host.freezeAll {on: true}`. *Unfreeze* on that row, or on the banner, sends `{on: false}`. The command is the owner's only: no agent tool sends it. It acts on the host it is sent to, and the other hosts run on.

(3) **What stops.** While the freeze holds:
- Every thread's processes are frozen at once, including the agent CLI. Each thread's cgroup leaves (`cli/`, `job/`, `undeclared/`) get `cgroup.freeze` 1. A host without cgroups SIGSTOPs each CLI's process tree, the CLI first. A process that starts later (a Run card, a new cgroup) is frozen at the next engine tick.
- No message, notice or wake-up reaches an agent, and no agent process starts. A message, including the owner's own, appears in the conversation at once and goes to the agent at the thaw, per thread and in the order it was sent. The thread shows the wait line "Waiting for the machine (all work is frozen on this host)".
- The watchdogs restart no frozen CLI for its silence or for a message it has not taken. At the thaw they count from the thaw, with one AckTimeout of grace.
- The merge train starts no train, auto-merge and auto-deploy approve nothing, the self-update installs nothing, and the quiet check (V0.195) wakes no agent.

(4) **The guard's own freezes.** The guard keeps them during the owner's freeze. A guard thaw of a leaf the owner froze is remembered but not written, and the guard moves no process between leaves, because a process moved into a leaf that is not frozen would run. At the thaw, a leaf the guard holds frozen stays frozen, and every other leaf runs. Without cgroups, a SIGCONT skips a pid the other side still holds stopped.

(5) **What runs on.** Watches are still evaluated: one that fires sends its notice to the agent at the thaw. A merge train that was already running when the freeze began runs to its end, so that it posts no false failure on the PR heads. The stage probes and the PR poller keep observing. The owner's own Run cards run. Their processes are frozen at the next tick only when they run in a thread's cgroup.

(6) **It outlives a restart.** The host keeps the time of the freeze (KV `freezeAll`). A fyrd that starts with it set freezes the agents and the processes again before it delivers anything. The self-update is held, so only a crash or a manual restart does this.

(7) **Where it shows.** `GET /api/state` has `freeze: {on, since}` while the freeze holds, and the stream sends `event: freeze` on each change. A front serves it as `hosts[].freeze`. Desktop and phone show one red line per frozen host with its *Unfreeze* button: the same component (`web/src/freeze-ui.tsx`), with 44 px targets on the phone. The line appears only after an owner's press, on this device or another. It takes no focus and changes no field, so typing goes on under it.

(8) **Not in this change.** The frozen memory is not moved to swap (V0.guard-swap (3) does that for the guard's freezes). There is no timed unfreeze, and no freeze of every host from one press.
