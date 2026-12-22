# V0.web-wire-types: the client's wire types are split by concern, and the state, a thread, a project and an event's envelope get the host key check

→ amends V0.dto-contract-fixtures (more endpoints checked). No rule change.

**Why.** `web/src/types.ts` held every wire type in one file of about 900 lines. And the key check of V0.dto-contract-fixtures, which fails the typecheck when the client reads a key the host never sends, covered the Settings, PR and folder endpoints but not the records the client reads most: the state, its threads and projects, and the stream's events.

1. `web/src/types/` holds the wire types by concern: `thread.ts` (the thread, its attention, questions, decisions, PR, tasks and wake-ups), `project.ts` (projects, groups, provider policies, profiles), `events.ts` (the events of the stream and the timeline), `change.ts` (changes, their needs and offers) and `state.ts` (GET /api/state, the command reply, folder listings). A pure move: no type changed.
2. `internal/server/dto_contract_test.go` writes fixtures for `api.State[api.Thread, api.Project, provider.Profile]`, `api.Thread`, `api.Project` and `store.Event`, and `web/test/contract-dto-keys.test.ts` checks the client's types against them.
3. Keys the client adds itself or that Go types as `any` are left out with their reason next to the check: the host a front stamps on a record (`host`, `hostId`, `rid`, `hostOffline`), a linked project's `members` and `imageFrom`, the stream's `deleted` frame, the old single-object quiet hours, and the state's `deploy`, `hostMarks` and a front's hosts' `deploy`, `update`, `freeze` and `profiles`. An event's `data` is raw JSON in the host's log, so only the envelope is checked.
4. **Drift found:** `ThreadDTO.settle` (`delivery`, `why`, from V0.delivered) was declared but never sent, because `api.Thread` shadowed the thread's settle record with an empty object. V0.delivery-row-wire fixed the host side; the check now covers it.
