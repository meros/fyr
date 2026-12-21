# 0053 Core speaks of work and its delivery; GitHub is the default adapter behind a seam

Date: 2026-12-21 · Status: **accepted** (the owner chose the seam and the predicate); built (V0.open-work) · Builds on 0052 (delivered, wherever it landed), 0024 (changes v2), V0.changes-code-only · Amends 0035 (core types may name a PR; now only an adapter does) · Spec: 7.6, 5.3

## Context

0052 made "done" a delivery and left four things for later. The biggest is that the core model still thinks in pull requests. An audit on 21 Dec, on 0052's branch:

| Where | What names GitHub |
|---|---|
| `internal/core` | 51 of 94 non-test files name a PR. Core imports no other internal package: the coupling is in the words and rules, not in imports |
| Rule vocabulary | `noOpenPR` (rules.go) and `workDone` = "no open PR" (settle.go, SPEC 7.6 and 5.3) |
| Claims | `need` (a ready PR), `merging`, `ci` ("Waiting for CI on #N", attention.go) |
| Merge mechanics in core | mergeask.go, merging.go, automerge.go, train.go, prfold.go, prurl.go, rowpr/ (about 1,300 lines) |
| Playbook | "what a project does around and after a pull request" (playbook.go) |
| Engine | The real adapter boundary is `OutsideDeps`, `EffectRunner` and `GitReader`. But `internal/github`, `ghclient`, `gitwt` and `mergetrain` are imported directly by change_tools.go, outside.go, playbook.go, engine.go, mergetrain.go, projects.go, records.go and transhost.go |
| Dead generality | Change kinds infra/host/data/doc/design/other exist only so old records load (V0.changes-code-only). SPEC §12 Modules has no code. `SettleOn.Kind` is always "change". change.go's header predates code-only |
| Agent prompt | The GitHub lines are gated by `Setup.GitHub` (prompts.go): the one place that already treats GitHub as optional |

`WorkDoneAt` already read two sources (an open PR, or git's open branch), so "open work from several adapters" exists. It just has no name.

## Options for where the forge lives

| Option | For | Against |
|---|---|---|
| A. Vocabulary only: neutral rules and claims; merge code stays as it is | Small | Nothing stops the next rule from reading a PR again |
| B. A separate package `internal/forge/github` that imports core | A Go package boundary | GitHub's reducer steps (the merge gate, settle on land, the merge in text, the train, auto-merge) run between neutral steps in a strict order and use many unexported core helpers. Moving them out means exporting the reducer's internals and reordering its after-steps: days of work and the largest regression risk |
| **C. A seam inside core, enforced by a test** | The forge's rules live in `forge_*.go` behind `core.Adapter` and a few accessors. A test fails when any other core file reads a PR, names the PR type or calls a PR predicate. The reducer's order does not change | The boundary is a test, not the compiler |

The owner first chose the long-term best option; once B was sized, the owner chose **C**.

## Decision

1. **Core has two adapter-neutral questions: what is open, and what was delivered.** *Open work* (`core.OpenWork`, `NothingOpen`; the Rule condition `nothingOpen`) is the list of items each adapter says are still open. *Delivery* (0052) is where finished work landed, which each adapter checks for its own kinds. No core rule outside the forge files names a PR, a branch's PR or CI.
2. **One predicate everywhere** (the owner's choice). `workDone`, "settle when merged", a `merged` delivery and a goal's readiness all wait for `nothingOpen`. So "settle when merged" now also waits for a pushed branch with no PR that has not landed, as `workDone` already did. A refusal names the open items ("branch fix-x has not landed").
3. **Adapters** (`core.Adapter`: `Name`, `Open`, `Claims`; adapter.go). The forge (GitHub: PRs, checks, reviews, merge asks, the train, auto-merge) gives its open PRs and its waits (the claims `need`, `merging` and `ci`). Git gives a pushed branch with no PR that has not landed. Run cards give their waits (`run-request`, `command`) and are never open work. Claims from adapters take their place in `ClaimOrder`, so the row reads as before.
4. **The boundary.** In core, GitHub's rules are the `forge_*.go` files, and the `PR` record, its states and its checks are declared there (`forge_model.go`). A change carries its PR as data (`Change.PR`). Other core code reads it only through the adapter and accessors in forge.go (`HasForgeItem`, `ForgeMerged`, `ForgeBusy`, `ForgeNumber`, `ForgeRepo`, `LandedCommit`). `TestForgeStaysBehindItsSeam` walks the syntax tree of every other core file; the frozen load passes (migrate.go) are the one exemption. In the engine, only `forge_*.go` and `deps.go` import `github`, `ghclient` and `mergetrain`, and only `git_*.go` and `deps.go` import `gitwt` (`TestAdaptersStayBehindTheirSeams`).
5. **Git after a command.** A Run card may merge and push a branch, and one with `settle: true` wakes no agent, so no run reads git after it. Fyr reads git when the command ends, before its result reduces.
6. **The default GitHub experience does not change.** The code moved files and gained accessors; the existing core and engine tests of merge asks, CI gating, the train and auto-merge pass unchanged.
7. **Not brought back:** in-flight change cards for non-code work (V0.changes-code-only). An adapter contributes open items, waits and deliveries, never a card the agent declares.

## What was left out, and why

- **The PR record stays on `Change`** as the forge's data instead of moving to a neutral proposal record. Moving it would change the API, the client's types and the store for no change in behaviour; the test already keeps it the forge's alone.
- **The old change kinds** (infra, host, data, doc, design, other) stay as load-only vocabulary: folding them into `code` would rewrite stored history for no change in behaviour.
- **The settled row's delivery slot** (0052) is its own topic, handed to its own thread.

## Consequences

- A project with no GitHub remote gets the same rules as one with GitHub. What differs is only which adapters give it open items and deliveries.
- A second forge is a second set of forge files behind the same interface. 0035's "one forge for now" still holds.
- A new core rule that needs GitHub goes in a forge file, or reads it through the adapter; the test tells whoever forgets.
