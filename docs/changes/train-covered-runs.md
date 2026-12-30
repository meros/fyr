# V0.train-covered-runs: what a passed merge train cancels is exactly what stops counting, whatever the CI jobs are called

→ SPEC 8.4 (Gate contract, Green); amends V0.merge-train and V0.merge-queue (2).

**Why.** After a train passed, Fyr cancelled every run still going on a member's head, but excused a cancelled or running check `X` only when a status named `local/X` was green. A train always posts `local/test`, so this worked only in a repo whose CI job is called `test`. In a repo with jobs `Tests 1/6` to `Tests 6/6`, Fyr cancelled the jobs, read the cancel as "CI failed" and closed the merge ask; before the cancel, the running jobs held the ask although the train had passed. It also cancelled runs of workflows the gate does not cover, such as a scan or a build for another system.

1. **The gate says what it covers.** The gate script prints `merge-queue: covers <file>...`, the workflow files whose every `pull_request` job it stands in for. Fyr cannot tell this from names without guessing, so with no such line it cancels nothing, and the members wait for their own checks. This repo's script names `pr.yml`, and not `mac-pr.yml`. A repo whose branch rules require the checks names none: GitHub does not merge past a cancelled required check.
2. **Record, then cancel.** Fyr stores the ids of the covered runs that are queued or running, and only then cancels them. No read of the checks can see a cancel without its record, also after a restart; when the store fails, nothing is cancelled. Records are kept 30 days.
3. **One set.** A check of a recorded run that is still going or was cancelled does not count while the head's `local/test` is green. A job that failed counts, also in a recorded run (so a summary job that fails because its siblings were cancelled counts too). A cancel by a person or a concurrency group on a run Fyr did not record counts as before. A push makes new runs, so it takes nothing from the old head's train.
4. **As before:** a `test` that is queued or cancelled beside a green `local/test` does not count, with or without a train (V0.ci-superseded-checks), and "Re-run failed" still includes cancelled runs, since one may hold a job that really failed.
5. **The log** names each run Fyr cancels, with the PR and the head.

What the owner sees: the situation is "this PR passed its train; can I merge it?". The merge ask opens on the train's result instead of closing with failed checks that Fyr cancelled itself. No screen changes.
