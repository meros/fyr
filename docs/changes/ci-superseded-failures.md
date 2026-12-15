# V0.ci-superseded-failures: a failed check that a newer run of it replaced no longer fails CI

→ amends V0.ci-superseded-checks (1), which covered only a cancelled run.

Why. An agent pushed a fix, then edited its PR's description. The edit started the PR-hygiene workflow again. GitHub kept the first run, which had failed on the old description, in the head's rollup next to the new run. Fyr read that old failure as current:

- **The merge ask was refused** with "CI failed on <head>: pr-hygiene" while the new run was still in progress. That run passed half a minute later.
- **A real failure never reached the agent.** The checks condition stayed `fail` from the stale run onward. When `lint` failed a minute later, the condition did not change, so fact.blocks had nothing new to say (it speaks only when the status moves). The agent waited on its watch for CI to pass, which could not fire.
- **The row went to Unblock as "CI failed".** Five minutes after the turn ended, the thread counted as Stopped on a failure. The agent never heard about `lint`.

(1) **The newest run of a check says what the check is.** A check run on a head doesn't count when the head has a newer run (a later `startedAt`) with the same name in the same workflow, whatever the older run's conclusion. A failure that a re-run replaced no longer fails CI. While the re-run is in progress, CI is pending: the thread shows "Waiting for CI" and a merge ask waits for the result instead of being refused. A newer failure replaces an older pass as well.

(2) **A skipped run replaces only a cancelled one.** A workflow that runs on several events often does its work on one event and skips on the others. A skipped run started later does not hide the real result of the run that did the work. A cancelled run with no start time is still replaced by any run that wasn't cancelled, as before. A check of the same name in another workflow never replaces it.

(3) **Effect on the case above.** The stale PR-hygiene failure no longer counts, so CI is pending while its re-run goes. When `lint` fails, the condition moves from pending to fail. fact.blocks then wakes the agent with "CI failed on PR #N", and the open merge ask closes and says the same. The agent works on it, and the row shows the muted "Agent is fixing CI" instead of Unblock.

Tests: `internal/github/superseded_test.go`.
