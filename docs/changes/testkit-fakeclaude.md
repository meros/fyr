# V0.testkit-fakeclaude: the fake Claude CLI is a test kit

No rule change.

The scripted stand-in for the `claude` CLI that tests run as a child process (`FYR_FAKE_CLAUDE=1`) is test code, not an adapter, so it moves from `internal/cli/claudecli/fake` to `internal/testkit/fakeclaude`. The engine, front, agent, runner and stream-json tests import it from there; `docs/PROCESS.md` names the new path.

1. **One run is one value.** The package globals (the write and request locks, the pending requests, the queue, the hooks initialize registered, the session, model and MCP server, the background and deaf state) become fields of a `fake` that `Main` makes from the process's arguments and stdout.
2. **Its verbs are in files by kind:** `turn.go` picks the verb by the message's first word; `verbs_basic.go` holds the verbs that end their turn themselves, `verbs_background.go` the ones that leave work running, and `verbs_tools.go` the ones that run a tool and take in queued messages. The protocol (writes, control requests, the queue, result and the Stop hook) is in `protocol.go`, the transcript in `transcript.go`, the MCP client in `mcp.go`, and `-p` in `print.go`.
3. What the fake writes is unchanged: every verb, message and string is the same.

*Tests:* every test that runs the fake, unchanged: `internal/engine`, `internal/front`, `internal/agent`, `internal/runner`, `internal/cli/claudecli/streamjson`. `internal/core` `TestNoRawVocabulary` lists the fake's words by its new files.
