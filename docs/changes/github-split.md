# V0.github-split: how fyrd calls GitHub is its own package, and the PR watcher's files are split by concern

→ V0.8, V0.173, V0.178. No behaviour changes.

`internal/github` held two things: a client (the gh runner, the meter that counts every call, the budget that holds polls back, the conditional reads by ETag) and the PR watcher built on it (the poller, the batched read, the detail, which checks gate a merge, the merge, re-runs, issues, deploy watches). Its biggest files mixed several concerns: `detail.go` held the detail, the check gating, the merge and the re-runs.

1. **Two packages.** `internal/ghclient` holds the client: `Runner`, `Gh`, `GhIn`, `Meter`, `Budget` with its priorities, `ErrBudget`, `RestGet` and the rate reads. `internal/github` imports it, and the client imports nothing of the watcher, so no cycle. The split works as packages because the client needs no PR type: everything it handles is a gh call, its arguments and its answer. The budget's saved state keeps its key `github.budget`, so a host keeps its rate-limit wait across the update.
2. **The facts kept across a restart stay with the watcher.** `cache.go` saves whether a repo has CI, its rules, its default branch, its deployments and final deploy statuses. Each is a fact the watcher reads and its types are the watcher's, so moving it to the client would make a cycle. Only the budget's own saved state moved.
3. **The watcher's files, by concern:** `github.go` (reading a PR and its repo's facts), `checks.go` (Counts, Gating, CheckState), `merge.go` (MergeBlock, Merge, MergeChecked and the retries while GitHub is in trouble), `rerun.go` (FailedRuns, RerunFailed), `poller.go` (Poller, Kick, the poll loop), next to `batch.go`, `detail.go`, `issues.go`, `deployments.go` and `create.go`. The code moved word for word, except that MergeBlock now compares a check's state with `checkFail` and not with the bare word.
4. `internal/setup`: `installGH` and its download, checksum, unzip and untar helpers move from `setup.go` to `installgh.go`, unchanged.

*Amended by V0.github-client: the ETag cache is a `ghclient.ETags` value, and `internal/github`'s `Client` owns one of each part of the client and the facts kept across a restart.*
