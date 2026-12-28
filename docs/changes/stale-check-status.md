# V0.stale-check-status: a check that ended counts as finished, also when GitHub still lists it as in progress

→ V0.112, V0.136, V0.178, 5.10. *Amends V0.112: which check is running.*

Why: a green PR in an auto-merge repo did not merge for over an hour, while other PRs of the repo did. One of its checks had the status in progress, the conclusion success and an end time 6 s after its start; its workflow run had completed with success. GitHub had missed the check's last status update, and such a record does not change by itself. REST and GraphQL both returned it that way. Fyr read only the status, so the PR stayed "6 of 7 checks done" and its merge ask stayed held.

Situation in `docs/INFORMATION.md`: "Is it moving?". The wait said a check still ran, and none did.

(1) **The rule.** A check run whose status is in progress has finished when it has a conclusion and an end time that is not before its start. Its conclusion counts as for any finished check: a failure is a failure.

(2) **What stays pending** (V0.112). A check with no conclusion or no end; one whose end is before its start, because that result is an earlier attempt's; and a queued check, whatever result it carries, because it has not started. A rerun beside the stale record decides as before (V0.ci-superseded-failures). An empty check list on a repo with CI is pending.

(3) **One reading.** `CheckState` holds the rule, so the poll, the merge ask, the PR tab and the host's last read before a merge agree. The poll's batched query also asks each check for `completedAt`: one more field of a node it already reads, so no more GitHub points.

(4) **Not added: a line for a PR that waits long after its run completed.** (1) removes the only known case. GraphQL gives a workflow run no status of its own, so the line would need another GitHub read for each waiting PR, with its own cache and timing.

Tests: `internal/github/stale_status_test.go`.
