# V0.merge-queue: many open PRs are tested in one merge train, and a green local/test stands in for a cancelled test

→ amends V0.ci-superseded-checks (2) and V0.ci-self-hosted (5).

Why: the self-hosted runner takes one job at a time, about ten minutes each. With twenty PRs open, the queue was hours long. Each merge made the others stale: a thread rebased and pushed, and that started its job again at the back of the queue. Most of the runner's time went to heads that never merged.

(1) **A merge train.** `scripts/merge-queue.sh <pr>...` merges the heads of the given PRs onto origin/main in that order, on the branch `mq/train-<first>`. A PR that conflicts with main or with the PRs before it is left out and named, and its thread rebases it. The script runs quick checks (go build, go vet, gofmt, the web typecheck), then the PR gate once on the train: the steps of `pr.yml` and `scripts/ci-local.sh`, under the same lock, on this host or on `FYR_MQ_HOST` over ssh. When the gate passes, it posts `local/test=success` on each PR head that has not moved since. Merged in the train's order, main ends on the tree that the gate tested. The merges themselves stay the owner's or auto-merge's.

(2) **A cancelled `test` no longer holds a PR that has a green `local/test`.** V0.ci-superseded-checks (2) let a green `local/X` stand in for an `X` that had not finished. A queued job that is cancelled to free the runner for a train now counts the same way. Without a green `local/X`, a cancelled `X` still fails, and so does a red `X` (`internal/github/detail.go` `localFallback`).

(3) **A thread whose PR is in a train does not push only to catch up with main.** A push moves the head, so the train's status no longer applies to it, and the PR goes into the next train.

(4) **A stacked PR is left out.** A PR whose base is not main would merge into its parent's branch, so what lands on main is not what the train tested. The script leaves it out and names it, and its thread retargets it to main first.

*Amended by V0.train-covered-runs: a job of a run Fyr cancelled after a passed train no longer needs a status of its own name.*
