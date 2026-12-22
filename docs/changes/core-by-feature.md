# V0.core-by-feature: internal/core reads by feature: each feature's commands, Input kinds and args live in its own file

→ a refactor of `internal/core`. No rule change.

Why: a reader looking for one feature had to visit four files. `actions.go` held the Effect type, the Args helpers and one init that registered about thirty owner commands. `kinds.go` held the kind names, args types and registrations of a dozen unrelated features. `vocab.go` held the effect kinds, and `notices.go` held generic text helpers next to the notice rules. The word "Action" also meant three things: the owner's commands, the agent's buttons (ActionSpec) and the action.run kind.

1. `effect.go` (formerly `effects.go`) holds the Effect concept: `Effect`, `EffectKind` and its constants, `Script`, `Press`, `EffectReq`, `ErrReportLater` and the reduce of `effect.result`.
2. `command.go` (formerly `actions.go`) holds the owner command registry: `OwnerCommand` (formerly `Action`), `OwnerCommands` (formerly `Registry`), `Args` and `register`. Every command registers in its feature's file: `send.go`, `title.go`, `ask.go`, `run.go`, `changeend.go`, `settlecmds.go`, `snooze.go`, `inbox.go`, `view.go` and `handover.go`. The name `Command` was already taken by the agent CLI's slash commands (`commands.go`).
3. `kinds.go` keeps only the agent's and the process's kinds. Every other kind's name, args type and registration moved to its feature's file: asks and decisions to `ask.go`, change open, update and PR reads to `changekinds.go`, offers and presses to `actionspec.go`, view kinds to `view.go`, deploy reads to `deploy.go`, issue kinds to `issue.go`, message delivery to `send.go`, slot kinds to `slot.go`, handovers to `handover.go`, and the agent's retitle (`KindThreadRetitle`, formerly `KindThreadRename`) to `title.go`.
4. The generic text helpers `str`, `cmpOr`, `detail` and `article` moved to `text.go`.

The changes are Go identifiers and file moves only. Wire kind names, JSON shapes, stored records and MCP tools stay the same. A dump of every registered Input kind (name, sources, flags) and of the owner command list is byte-identical before and after.

Left in place: the host commands are declared in `internal/core/hostkinds` and the engine (V0.host-commands-declared). `FyrEffect` stays in `actionspec.go` beside the buttons that run it. The result wording (`ranText`, `requestText`, `target`) stays in `notices.go` beside `resultNotices`, its only reader.
