# V0.gate-release-room: the gate lets its next held command run only when the memory free above the reserve fits what that command is predicted to take

→ V0.gate-release-paced, V0.guard-wake (E3), V0.admission-tidy, V0.load-sim. *Amends V0.gate-release-paced (3) (when the next held thread is released).*

(1) **What happened.** On a laptop host the gate held six heavy commands, mostly 3 GB smoke runs of a learned class. Memory kept going short on spikes of the agents' stall and recovering within a minute. Each time the stall was calm, the gate let the next held command run, at 23 % and then 27 % of the agents' 12 GB free, with the CPU slowdown at 2.4x and then 5.3x. A minute later only 4 % was free and the guard froze a run. The queue drained one command at a time, and each step pushed memory back under.

(2) **The cause.** The gate's release used the wake rule's test (`wakeFine`). While a wake cap holds, that test reads only the stall and not the headroom. That suits a frozen job, which already holds its memory. It does not suit a held command, which has not started and will take its whole peak.

(3) **The rule.** On top of V0.gate-release-paced's rule, the next held thread is released only when the memory free above the reserve (headroom minus reserve, times the agents' memory) is at least the memory its command is predicted to take. That prediction is admission's (`SlotClassNeed`): the class's learned peak, else the prior (the agents' memory / `slots`). The gate now keeps each held command's class for this. Two exceptions keep the queue from starving:
- the need is capped at all the room above the reserve, so a command bigger than that still runs once everything else has ended;
- with no heavy work running and nothing frozen, the command runs on the old test (one always runs).
While the gate waits for room it logs once: "guard: the gate holds its next command: it needs 3.0 GB and 1.6 GB is free above the reserve …".

(4) **Never interrupt the owner.** Nothing new reaches the owner's screen. A held thread keeps the same Waiting reason it had and waits longer. It is told when its turn comes, as before.

(5) **The simulation.** A new invariant, `release-short`, fails a run where the gate (not the pool's queue) lets a held command run beside other heavy work into less room above the reserve than its class's learned peak, and memory goes short within `GateSettle`. A new scenario, `release-room`, models the incident: a 4 GB dev stack runs as a service, another thread's 3 GB check runs, the desktop takes memory for 3 min, and five threads start a learned 3 GB smoke run, so the gate holds them. `FYR_SIM_ONLY=<scenario>` runs one scenario alone.

| scenario | before | now |
|---|---|---|
| `release-room` | `release-short` 3 times (3 GB runs into 2.2–2.6 GB of room); all done in 33 min, longest wait 21 min | no violation; all done in 40 min, longest wait 36 min; critical stall the same (918 s) |
| `incident-retry` | `release-short` (a 1.2 GB test into 0.0 GB of room) | no violation, the rest of the row unchanged |

The price is time: a held command waits until it fits, not until the stall is calm, so the queue drains more slowly.

Tests: `internal/guard/tick_test.go` (TestReleaseGateWaitsForRoom); `internal/engine/sim_test.go` (TestSimLoad, `release-room`).
