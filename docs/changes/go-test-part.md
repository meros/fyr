# V0.go-test-part: the Go tests of one folder are booked as what they are, not as the whole suite

→ SPEC 8.2. Amends V0.144 (1) (`go test ./...` was any `./…/...`).

**Why.** The situation: an agent changes one package and runs its tests before it goes on. `go test ./internal/github/...` had the class of `go test ./...`, so a run of a few seconds was booked with the suite's cores and wall time. A class with the suite's wall times is not short, so the run could not use the lane for short jobs (V0.short-class) either. While something else on the host made new jobs run slowly, it was held with the full builds, for many minutes at worst, though in the same stretch runs of single packages, which had a class of their own, went through the lane at once.

A line with a small run and a large one had the opposite error. On a host that had learned `go test` as a class, `go test ./internal/x && make go-test` was a `go test`, and the suite in it was booked and learned under that name.

1. **The suite** is `./...`, or `./<folder>/...` for a folder that holds most of a module: `internal`, `pkg`, `cmd`, `src`, `lib`, `libs`, `apps`, `services`, `modules`. `-run` does not change that: every package's tests are still built.
2. **Any other `./<path>/...` is class `go test`**, the class of a run that names its packages. It is still a heavy job: it is admitted, it learns its own cost, and until it has, it is booked at the prior.
3. **A part never names a line that runs more.** A pattern may be marked `part` (also in the host's `heavyCommands`). It names the line only when no other pattern matches (a learned guess counts only when it matched more text) and no script or make target of the line is heavy. A pattern the host learned under a part's name is a part too.

The budgets, the memory guard and what holds a job when memory is short are unchanged.

**Simulated** (the busy evening of V0.queue-fast-fair, with two more threads that run ten small Go test runs of 15 s each; "loaded" adds a program outside the queue that asks for 6 of the 8 cores for 25 min):

| | small runs' mean wait | their longest | the other jobs' mean wait | freezes | killed |
|---|---|---|---|---|---|
| before | 11 s | 20 s | 1 min 32 s | 0 | 0 |
| now | 10 s | 10 s | 2 min 3 s | 6 | 0 |
| before, loaded | 18 s | 1 min 40 s | 3 min 58 s | 0 | 0 |
| now, loaded | 10 s | 10 s | 4 min 18 s | 1 | 0 |

All jobs finished in each. The small runs' gain is in the longest waits, and the larger jobs pay some of it. A queue that is long because the host is full stays long.

*Tests:* `internal/heavy/gotestpart_test.go`.
