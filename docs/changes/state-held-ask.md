# V0.state-held-ask: an agent reads that its merge ask is held, and why

→ V0.136, V0.96, V0.workspace-core, SPEC 5.12 (`fyr_state`).

Why: Fyr holds a merge ask while CI runs on its head, and tells the agent so once, in the tool's reply. After that `fyr_state` counted only the open questions, so a held ask was nowhere in it, and an agent that looked took its ask for lost. That helped hide a PR that was stuck for over an hour.

(1) **`fyr_state`.** A change with a held merge ask has the line `merge ask held: <why>`, for example `merge ask held: Waiting for CI: 6 of 7 checks done`. The why is the one the owner's change card shows (`heldNeed`). The thread line counts the held asks beside the questions that wait for the owner.

(2) **`change_list` and the `workspace` manifest** had the same gap. `change_list` adds the same words to the change's line, with the why cut at 80 characters, inside its 4,000. The manifest adds `mergeAsk=held(<why>)`.

(3) **Not changed.** When an ask is held, opened, closed or merged, and what the owner sees.

Tests: `internal/core/stateheld_test.go`, `internal/engine/stateheld_test.go`.
