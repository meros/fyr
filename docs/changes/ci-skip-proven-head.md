# V0.ci-skip-proven-head: a PR's gate passes in seconds on a head whose `local/test` already passed

→ amends V0.ci-self-hosted (what `pr.yml`'s job runs); builds on V0.ci-superseded-checks (2) and V0.merge-queue.

Why. The one self-hosted runner runs a PR's gate in about 8 min, and with many PRs open the queue in front of it reached over an hour. A head that `scripts/ci-local.sh` or a merge train (`scripts/merge-queue.sh`) has already tested carries the status `local/test=success`, and Fyr already counts that as the head's CI. Its `pr.yml` run still waited in the queue and then ran the same steps again. Cancelling that run instead is worse: a cancelled `test` that nothing replaced reads as failed CI in Fyr.

(1) **The job's first step after checkout reads the head's `local/test`** (the combined status of the PR's head SHA, through `gh` in the dev shell, with the job's token and `statuses: read`). When it is `success`, the gate's steps (`make test-ci`, the Nix packages, gitleaks) are skipped, and the job passes. Otherwise, including a pending or failed `local/test` or a failed lookup, the gate runs as before.

(2) **It is read when the job reaches the runner, not when it was queued.** A train that finished while the run waited counts, and nothing has to set a label or cancel a run.

(3) **The same steps ran.** `local/test` is posted only after `make test-ci`, the Nix packages and gitleaks passed on that head (`scripts/ci-local.sh`), or on a train that holds it (`scripts/merge-queue.sh`). Only people with write access can post a commit status.

(4) **What Fyr sees.** The runner's `test` passes on that head, so V0.ci-superseded-checks (2) lets `local/test` drop out, as it does after any green runner `test`.
