# V0.gitfacts-budget-flake: each git call of the git observer has its own time budget

→ host; SPEC 0.5 V0.59 (3), #35.

`TestGitEnd` failed on a busy host during a full `make test`: the facts of a checkout came back with Head, Base and Default empty, and it passed alone. The test was right. `Facts` ran its ten git calls under one 3 s budget for all of them, and on a loaded host, where each start of git is slow, the budget ran out part way and the facts after it were left empty, as if the checkout had no head. `End` had the same shared budget, and there a timeout on the branch lookup read a live branch as gone.

Each git call now has its own 3 s budget. A call that runs out means git hangs (a lock, a dead mount): the calls after it fail at once, so a hung checkout still costs one budget. `End` answers "not known" when git hangs before it has read the branch, instead of "gone". `TestGitHangIsNoAnswer` covers both.
