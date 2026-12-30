# V0.merge-train: Fyr forms and runs a merge train by itself when PRs pile up on one repo

→ amends V0.merge-queue, V0.102 (auto-merge) and SPEC 8.4 (new).

*Amended by V0.update-waits-for-work: no train starts while an update is coming, and an update waits for the train that runs.*

Why: V0.merge-queue gave a script that tests many PRs in one gate run, but someone had to notice the pile-up, pick the PRs, run it, bisect a red train by hand and tell each thread not to push. With one self-hosted runner and about ten minutes a job, twenty PRs that wait at once are hours of queue, and each merge sent the other threads to rebase and the back of the queue.

(1) **Detect.** In a repo whose checkout holds `scripts/merge-queue.sh`, 3 or more open PRs with an open merge ask on their current head and pending checks make a pile-up. Fyr forms a train of them, oldest ask first, at most 8 (SPEC 8.4).

(2) **Run.** The train runs the script under one heavy slot of the host's admission, one train at a time. On green the script has posted `local/test` on each unmoved head; only then Fyr cancels those heads' own queued or running runner jobs.

(3) **Bisect.** On red Fyr halves the train until it finds the shortest failing prefix; its last PR gets the blocking condition `train` fail, and its thread is told. The rest join the next train.

(4) **Tell.** Each member's change has the observed condition `train` (pending, ok, fail), so its thread reads "in train-N, do not push to catch up" as a [Fyr] line; a PR the train left out for a conflict reads "rebase on main after train-N lands".

(5) **Order.** Auto-merge approves the members of a passed train in train order only; the owner's own press is not held.

(6) **See.** One train line at the top, in the stall line's place, the same on desktop and phone, shows the train and its state. It appears by itself, so it takes no focus and moves nothing the owner types in.

*Amended by V0.work-out-of-fyrd: the gate runs in the agents' slice, not in fyrd's cgroup.*

*Amended by V0.train-covered-runs: only the runs of the workflows the gate names are cancelled, and exactly those stop counting.*
