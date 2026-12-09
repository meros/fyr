# V0.agy-skills-discovery: Antigravity discovers repo skills and Fyr keeps late ACP command updates

→ V0.79 (1), V0.new-thread-skills, V0.self-improve-skill, V0.agy-adapter, decision 0045.

Two gaps kept the repository's skills (such as `fyr-improve`) out of Antigravity sessions and Fyr's Skills list:

1. **Repo skill discovery (`.agents/skills.json`).** The repository's skills live under `.claude/skills/`, which Claude Code scans but Antigravity does not. `.agents/skills.json` registers `.claude/skills` as a workspace skill entry so Antigravity discovers `fyr-improve` (and any skill added there later) from the same source of truth without duplicating files.
2. **Late `available_commands_update` (`internal/cli`, `internal/cli/agycli`, `internal/agent`).** Real `agy acp --stdio` sends `session/update` (`available_commands_update`) asynchronously, often milliseconds after `session/new` and `session/set_mode` return. Previously `acpSession.Initialize` snapshotted `c.commands` once on return and `available_commands_update` arriving afterwards updated `c.commands` silently without telling Fyr, leaving a thread without its commands and leaving a folder's cached command list stale. `cli.Commands` is now a typed session event (decision 0045): `agycli` emits it on every non-empty `available_commands_update` (reading `argumentHint` or ACP's `input.hint`), and `agent.Manager` filters it with the same `terminalOnly`/internal filter as `initialize` and forwards it to `OnCommands`.

Tests: `internal/cli/agycli/acp_test.go` (`TestACPLateAvailableCommandsUpdateEmitsEvent`), `internal/agent/commands_test.go` (`TestCommandsEventUpdatesOnCommands`).
