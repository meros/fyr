# V0.silent-stuck-result-order: a long command's result counts as output before it closes the command

→ SPEC sections 3, 5, 6 and 7; fixes the `thread-run-silent-stuck` invariant (V0.thread-invariants-recent-bugs) and the silence watchdog (V0.silent-turn-watchdog).

The incident: an `agy` turn ran a 20-minute `cargo test` (one `run_command` call, open from 11:09 to 11:30). Its last other output was a status note at 11:13. The memory guard froze and thawed the build twice meanwhile, and fyrd was stalled on a lock just before the result came. The result arrived at 11:30:01, and in that same second the invariant fired: "silentFor=16m48s activity=Thinking", on a turn that had just answered.

The cause is in the read loop (`internal/agent/turn.go`, `read`). For each batch from the CLI it handled the events first and stamped the session's last output (`heard`) only after. Handling a tool result closes the open tool and applies the digest. Between those two steps the session showed a live turn with no open tool, and its last output was still the one from before the command. A check that ran then (the engine's tick, or the watchdog's timer) saw a turn that had said nothing for the whole length of the command. The longer the command and the slower fyrd (a lock stall, memory pressure), the more likely a check landed in that window.

The change: `read` stamps `lastOut` as soon as a batch arrives, before it handles the events. `heard` still runs after them, to clear the unresponsive state once the events have acknowledged what waited.

Test: `TestToolResultIsOutputBeforeItClosesTheTool` (`internal/agent`). An adopted session waits on a command, silent for 16 min. Its result comes through the real read loop, and the test reads `Inspect()` at the moment the digest is applied. Before the fix the tool was closed while the last output was 16 min old. Now the last output is the result's.
