# V0.mergeable-unknown: GitHub's UNKNOWN mergeable keeps the last known conflict state, so a conflicting PR is not told "resolved → conflicting" again and again

→ SPEC 0.5 V0.8 (the PR snapshot), the fact notices (decision 0020).

GitHub answers `mergeable: UNKNOWN` while it recomputes a PR's mergeability, for example after a push to the base. The PR read set `Conflict` to `mergeable == "CONFLICTING"`, so an UNKNOWN read of a conflicting PR looked like a resolved conflict: the change's conflict condition went ok, the next read set it back to fail, and the agent was woken with "Merge conflicts on PR #N: resolved → conflicting" each time, with head and base unchanged.

(1) **The read says when it does not know.** `PR.MergeUnknown` is true for an open PR whose `mergeable` is neither `CONFLICTING` nor `MERGEABLE` (UNKNOWN, or left out). `Conflict` stays false on such a read.

(2) **UNKNOWN changes nothing.** On a read with `MergeUnknown`, the change's PR snapshot keeps the last known `Conflict`, and the conflict condition stays as it was. A transition, and so a notice, happens only between two known answers.

`TestConflictUnknownKeepsLastKnown` feeds CONFLICTING, UNKNOWN, CONFLICTING, UNKNOWN, CONFLICTING and expects one notice; then resolved, UNKNOWN and expects nothing new. `TestFetchMergeableUnknown` checks the read.
