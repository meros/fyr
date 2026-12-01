# V0.adapter-registry: one registry maps a CLI id to its adapter, and an unknown id is an error everywhere

→ V0.50, decision 0015, decision 0035. *Amends decision 0035's Seams row, which is stale.*

(1) **One lookup.** Three places mapped a profile's CLI id to an adapter, and they disagreed: the agent's `Manager.adapter` (with the `Config.Adapters` test hook) and its reattach copy errored on an unknown id, while `provider.AdapterFor` returned claude for any id it did not know, and the system agents' fast model called it directly, past the test hook. The built-in adapters now live in one map, `internal/cli/adapters` (`Lookup`, `ID` with "" as claude, `IDs`). The agent's start, reattach, handover and fast model all go through `Manager.adapter`; the provider package goes through the same registry.

(2) **An unknown id is an error.** A profile whose CLI this host's Fyr does not know (one written by a newer Fyr, say) no longer runs as claude. The agent refuses to start or reattach it; the provider list shows it as needing attention with the reason, lists no efforts, and refuses to list its models, sign it in or edit it. Its fast model is none, so Fyr's own calls ask for a model to be picked.

(3) **Smaller seams.** The agent package no longer imports `internal/claude`, `claudecli` or `agycli`: it reads messages as `cli.Msg` and the runner's sequence key as `runner.SeqKey` (`claude.SeqKey` is gone). Dead code is removed: the agent's `cliFamily` and `cli.Accepts`, which only tests called.

(4) **Decision 0035's Seams row is stale.** It says only the runner and `internal/claude` know Claude Code's protocol. The agent package reads the `stream-json` message shapes (tool calls, results, hooks, control requests) by design, as decision 0015 has every adapter speak that one format to the agent: what the seam keeps out of the agent is the CLI's flags, folders and process, not the message format.
