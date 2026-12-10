# V0.cond-ok-quiet: a coalesced condition notice whose last state is ok does not wake the agent

→ V0.95, SPEC 0020 ("Who is told what"), issue #966.

A condition notice (coalesce key `cond:<change>:<type>`, for example "Merge conflicts on PR #N" or "CI on PR #N") that is still queued when a newer state of the same condition arrives merges into one line: "conflicting → resolved". Until now the merged notice kept the higher urgency of the two, so a failure that cleared before it was delivered still woke the agent for a turn with nothing to do, often after the agent's own rebase had resolved the conflict.

Now the merged condition notice takes the urgency and the wake budget of its last state. A line that ends in the condition's ok word (resolved, passed) is Next: it goes out with the next tool call or turn and never starts a turn by itself. A line that ends in a failure (passed → failed, resolved → conflicting) still wakes at once. The line is kept, the wake budget is unchanged, and notices that are not conditions keep the higher urgency as before.
