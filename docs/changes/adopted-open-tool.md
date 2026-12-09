# V0.adopted-open-tool: a turn adopted after a restart in the middle of a tool call keeps that call open, so a long quiet command is not a deaf turn

→ V0.silent-turn-watchdog, V0.thread-invariants-recent-bugs (`thread-run-silent-stuck`), V0.6.

A fyrd restart while an agent's turn waited on a long command (a full test suite) adopted the process with a fresh stream digest. The digest's open calls were gone with the old fyrd, so the adopted session counted no open tool while the CLI still waited on the command. Its last output was the thread's `ActivityAt`, from before the restart, so 13 seconds after the restart the `thread-run-silent-stuck` invariant fired on a turn that was only running its tests, and the silence watchdog would have called the process unresponsive and restarted it in the middle of the command.

(1) **Adopt.** When the thread is running and its `ActivityKind` names a tool call (command, edit, read, search, web, agent, tool, approval), the adopted session counts one open top-level call of unknown id.

(2) **End.** That call ends at the first top-level tool result Fyr cannot match to a call it saw, at the first top-level assistant message (the model answers only once its call returned), or when the turn ends. A subagent's message does not end it.

(3) **Effect.** `Inspect().OpenTools` and the silence watchdog count it, so neither the watchdog nor `thread-run-silent-stuck` measures silence while it is open.

Tests: `internal/agent/adoptedtool_test.go`.
