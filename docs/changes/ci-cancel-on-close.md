# V0.ci-cancel-on-close: closing or merging a PR cancels its gate run that is still queued or running

→ amends V0.ci-self-hosted (which events start `pr.yml`).

Why. `pr.yml`'s concurrency group cancels a PR's older run only when a newer push starts a run. Closing or merging a PR started nothing, so a run still queued for it kept its place on the one self-hosted runner and later took a full slot (about 8 min) for a PR that no longer needed it. Measured over a week: a closed PR's run stayed queued after the close, and two PRs merged on `local/test` kept their runner job going about 7.5 min after the merge, while other PRs waited behind them.

(1) **`pr.yml` also runs on `closed`.** Its types are the default three (`opened`, `synchronize`, `reopened`) and `closed`. The closed event's run joins the PR's concurrency group, which cancels the run still queued or running.

(2) **The closed event's own job is skipped** (`github.event.action != 'closed'` in the job's `if`), so it never takes the runner. A reopened PR starts a new run as before.

(3) **What Fyr sees.** The cancelled run is on a closed PR's head, which no merge ask reads any more.
