# V0.merge-ask-one-per-pr: a thread has one merge ask per PR, an ask by URL binds to the change that tracks the work, and another thread's ask on the same PR and head is not repeated

→ SPEC 5.10 (Request), V0.one-tool-vocabulary, V0.136, V0.87 (2), V0.98 (5). Closes #859.

Why: the owner saw two cards for one PR and cleared them by declining, a press that carries no decision. Fyr matched an open ask only on byte-equal args, so a short and a full SHA of one commit made two asks, and so did an ask whose `args.change` named a second change record. A merge ask by the URL of a PR Fyr had not read yet made a new change titled `owner/repo#N` beside the thread's change on that branch; when Fyr later read the PR's branch it folded that change into the branch's change, but the ask kept naming the folded one, so the card and the agent's notice carried the raw `owner/repo#N` title. Nothing compared asks across threads.

(1) **Same head, same ask.** A merge ask on the same PR whose head names the same commit (a prefix of at least 7 characters, either way) and whose other args agree (the method, `sensitive`; the change record and its title do not count) returns the open or held ask (`Again`).

(2) **A new head or method replaces.** Any other merge ask on that PR in the thread is closed when the new one is recorded: `decision.closed {replaced: <new id>}`. The owner sees the new ask instead; the agent made it, so it is told nothing about the old one.

(3) **An ask by URL binds to the tracking change.** When no change of the thread holds the PR, the thread's one open code change on that repo with a branch and no PR takes it (Fyr reads the PR on that branch). With none, or more than one, Fyr makes a change for the PR as before.

(4) **An ask follows its change when it folds.** Folding a change into another (V0.87 (2), V0.98 (5)) points the open and held asks on it at the kept change, with that change's title, so the owner's answer reaches the agent about the change it knows.

(5) **Across threads.** The engine passes the other threads' open and held merge asks with each merge ask. When one is on the same PR and head, no ask is made: the tool says which thread's ask stands for it. The owner's answer goes to that thread; this thread still tracks the PR and hears when it merges, fails CI or moves. An ask on another head is a new ask.

The decline that reached no agent: the decline did reach it, at its next tool call (the PostToolUse context, which the event log does not record), as "Your change_request pr.merge on the change \"owner/repo#N\" was declined". The wrong title came from the second change record, which (3) and (4) remove.

Tests: `internal/core/mergeaskone_test.go`, `internal/core/retry_test.go` (another method now replaces), `internal/engine/mergeaskone_test.go`.
