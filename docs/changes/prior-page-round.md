# V0.prior-page-round: a job's memory limit at the prior is rounded up to a whole page, so it is never a few bytes under the prior

→ V0.load-invariants (`limit-under-prior`), V0.admission-memory, decision 0029 section 2. No rule change.

(1) **The cause.** A job of a class not learned yet, moved while less memory is free than the prior, gets the prior (the agents' budget / N) as its `memory.high`. The guard rounded it down to a whole page. When the budget is no multiple of N pages, the limit was up to a page under the prior, and `limit-under-prior` opened a card whose evidence showed the same size twice ("high=5.3 GB prior=5.3 GB why=prior"). With a fixed budget of 18 GB and 3 slots the division is exact, so it did not show; a parent's limit that moves (V0.parent-memory-limit) gives budgets where it is not.

(2) **The fix.** `unknownHigh` rounds the prior up to a whole page. The job gets less than a page more, and the limit keeps the promise that it is never below the prior. The invariant's check stays exact, with no tolerance.

Tests: `internal/cgroup/limit_prior_page_test.go` (TestJobLimitAtThePriorIsNotUnderItByARounding).
