# V0.typed-events-claude-under-claudecli: the claude CLI's stream-json client and its fake live under `claudecli`

→ decision 0045, step 4 of (5). It builds on V0.typed-events-adapters and amends 0035's Seams row as 0045 said.

**Why.** After step 3 only `claudecli` speaks Claude Code's protocol. Its client still sat at `internal/claude`, a top-level package any package could import, so the boundary held only by habit.

1. **The client moves.** `internal/claude` becomes `internal/cli/claudecli/streamjson` (package `streamjson`). The code is unchanged and only the package name differs. Its importers are `claudecli` and the runner's tests.
2. **The fake moves.** `internal/claude/fake` becomes `internal/cli/claudecli/fake`. Tests still drive the real client against it as a child process (decision 0003). The engine, front, agent, runner and client tests import it from its new path. `docs/PROCESS.md` names the new path.
3. **Nothing else changes:** no behaviour, no wire format, no stored data.
