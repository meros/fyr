# V0.deploy-cancelled-not-failed: a deploy run GitHub cancelled for a newer one is not a failure

→ SPEC V0.66 (2), (3), (4); V0.173 (final statuses are not read again).

A hosting repo whose apply workflow has a concurrency group cancels the running apply when a newer merge starts one. GitHub then marks the older commit's deployment `error`, and Fyr read that as "Deploy to <env> failed": a red condition and a wake on a change that went live a few minutes later with the next apply. Because `error` is a final state, the status was never read again, so the false failure stayed.

Now a deployment whose newest status is `failure` or `error` and whose log URL names a GitHub Actions run is checked once: Fyr reads the run (`repos/{o}/{r}/actions/runs/{id}`; when the URL names only the job, `…/actions/jobs/{id}` first for its run). A run that concluded `cancelled` makes the deployment `cancelled`, which keeps the condition pending ("deploy to <env> cancelled for a newer one"): no failure, no notice, and the watch goes on. The answer is cached with the final status, so the run is read once per deployment.

While a deployment is cancelled, each read of the watch also reads the newest deployment to that environment (`…/deployments?environment=<env>&per_page=1`, with its ETag). When it is later, its status is final, and its commit contains the change (the same commit, or `…/compare/<merge>...<deployed>` says `ahead` or `identical`, cached), its status is the change's: success or inactive makes it ok (production: live), and a real failure or error is a failure. That outcome is cached as the cancelled deployment's, so nothing more is read for it. A later deployment that does not contain the change, or that was cancelled too, decides nothing.

A failure or error whose log is not an Actions run, and a run that failed, stay failures as before.

`TestCancelledRunIsNotAFailure`, `TestCancelledThenLaterDeploySucceeds`, `TestCancelledLaterDeployWithoutTheChange`, `TestFailedRunStaysAFailure`, `TestCancelledRunThroughTheJob` (github) and `TestCancelledDeployIsPending` (core) check it.
