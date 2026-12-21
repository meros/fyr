# V0.open-work: core asks the adapters what is open and what waits; GitHub's rules sit behind a test-enforced seam

→ decision 0053. Amends V0.203 (workDone: "no open PR" becomes "nothing open on any adapter"), V0.settle-merge-fixes (2) (settle when merged waits for all open work, not only PRs), V0.delivered (2) (the `merged` check), V0.thread-claims (the claims `need`, `merging`, `ci`, `run-request` and `command` come from adapters). SPEC 7.6, 5.3, 12.

(1) **Adapters.** `core.Adapter` (`Name`, `Open`, `Claims`; adapter.go) is one place a thread's work lives. Core asks three: the forge (`forge`: GitHub's PRs, checks, merges), git (`git`: branches on this host) and Run cards (`run`).

(2) **Open work.** `core.OpenWork(t)` lists open items, `{source, change, what}`. The forge gives each PR that counts as open (`Change.OpenPR`); git gives a change with no PR whose branch has commits git has not seen land (was `OpenBranch`); a Run card is never open work. `NothingOpen(t)` is true when the list is empty.

(3) **One condition.** The Rule condition `nothingOpen` replaces `noOpenPR`. A Rule stored with `noOpenPR` reads `nothingOpen`, so no store migration is needed. `workDone` is no run, no wait and nothing for the owner, and `nothingOpen`. "Settle when merged" (`all(changeReached(main, landed), idle, nothingOpen)`) now also waits for an open branch, as `workDone` already did (the owner chose one predicate). The `merged` delivery check refuses while anything is open and names it: "work of this thread is still open (branch fix-x has not landed): land it or end it first". A goal's readiness counts any open item.

(4) **Waits.** The forge's claims (`need`: a change ready or stopped on a failure; `merging`; `ci`) and the Run cards' (`run-request`, `command`) come from their adapters and take their place in `ClaimOrder`, so the row, the attention and "does it need the owner" read the same as before.

(5) **The seam in core.** GitHub's rules are the `forge_*.go` files (merge asks, merging, auto-merge, the train, PR folding and URLs, Ready, change needs, merge in text, settle on land, fresh CI, the merge brief, sensitive PRs, issues, and the forge's parts of changes, actions, inputs, done, rules, deploys and invariants). The `PR` record, its states and its checks are declared in `forge_model.go`. Elsewhere core reads a change's PR only through the adapter and forge.go's accessors (`HasForgeItem`, `ForgeMerged`, `ForgeBusy`, `ForgeNumber`, `ForgeRepo`, `LandedCommit`). `TestForgeStaysBehindItsSeam` fails when another core file reads `.PR`, names `PR`, `PRState` or `Checks` and their values, or calls `OpenPR`, `PRWaitsOnCI`, `CIRunning` or `MainPR`. Struct fields may carry the data; the frozen load passes (migrate.go) are exempt.

(6) **The seam in the engine.** GitHub's engine code is `forge_outside.go` (was outside.go) and `forge_train.go` (was mergetrain.go); `PRCreate`, `GhRunner` and `forgeDeployEvery` are declared there for the rest of the engine. git's is `git_adapter.go` (reading checkouts, a change's worktree, a handover's worktree, a remote's name). `TestAdaptersStayBehindTheirSeams` fails when another engine file imports `github`, `ghclient`, `mergetrain` (outside `forge_*.go` and `deps.go`) or `gitwt` (outside `git_*.go` and `deps.go`).

(7) **Git after a command.** When a Run card's or a pressed script's command ends, Fyr reads git for the thread before the command's result reduces. A branch the command merged and pushed lands at once, also when the Run card settles and no agent run follows (V0.delivered (4)).

(8) **Words.** The watch tool's `workDone`, the Settle when done hint (shared by desktop and phone), and the playbook's "around and after a change lands" in its tool description, its setup prompt and the client's comments. `SettleOn` (the thread's `settleWhen`) loses `kind`, which was always `change` and which the client never read.

(9) **Unchanged.** Merge asks, CI gating, the train, auto-merge and when Settle when merged is offered (an open main PR) keep their behaviour; their tests pass unchanged.

(10) **Tests.** `internal/core/openwork_test.go` (every adapter's items, settle when merged waits for a branch under both names, the refusal names the open item), `internal/core/forge_seam_test.go`, `internal/engine/adapter_seam_test.go`, `internal/engine/git_after_command_test.go`, and the core and engine suites unchanged.
