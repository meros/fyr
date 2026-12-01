# V0.typed-events-callbacks: typed permission and checkpoint callbacks instead of Claude Code's hook objects

→ decision 0045 (2), step 2 of (5), second half. It builds on V0.typed-events-readers.

**Why.** `internal/agent` registered Claude Code hooks by name. It answered them with `hookSpecificOutput` objects and answered permissions with `{behavior, updatedInput}`. `agycli` called `Hook("gate", …)` and read `permissionDecision` back out of that JSON.

1. **`cli.Handlers` is typed.**
   - `Permission(PermissionRequest) PermissionReply`, and `Cancel`.
   - `BeforeTool(ToolCheck) Verdict`, where a verdict denies the call or adds a note.
   - `AfterTool(ToolDone)` and `Compacted()` return context for the agent.
   - `Stop(StopCheck)` returns a reason to go on.
   - `SubagentStop(agent)`.

   A nil handler has no opinion.
2. **`Session.Initialize` takes `cli.Checkpoints`, not a hook config.** Checkpoints name the tools to check, the check's timeout, and the other callbacks wanted. The agent asks for what `initHooks` registered before: the Bash gate with its 660 s timeout (V0.heavy-hold-in-call) and the subagents' stop always, and the feed's checkpoints only for a process with Fyr's tools.
3. **Only `claudecli` speaks hooks.** `claudecli/hooks.go` turns checkpoints into the same hook config, with the same callback ids as before, and turns replies into the hook and permission JSON the CLI reads. A claude process kept by the runner across the upgrade therefore keeps working: its registered ids still dispatch.
4. **`agycli` calls the typed handlers.** Its JSON round trip through a fake hook reply is gone.
5. **The agent's tests still send the JSON a claude process sends.** Small test helpers run it through `claudecli.Hook` and `claudecli.Permission`, so those tests now cover the encoding too. `claudecli/hooks_test.go` pins the config and every reply's JSON.

Not yet typed: `Initialize`'s answer (the CLI's commands) and `Launch.Result` and `Prober.Probe`, which still carry a result message. They follow with the adapters' own events (step 3).
