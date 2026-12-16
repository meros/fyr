# V0.agy-steer-reply-stored: an agy reply is shown when its step ends, not kept for a stopReason, and a turn that answered is not called silent

→ amends V0.agy-prompt-steer, V0.silent-turn-watchdog, V0.adopted-open-tool; `thread-run-silent-stuck` (V0.thread-invariants-recent-bugs). Closes #1069.

**Why.** On an Antigravity thread the owner asked for a status during a long turn. The agent answered in full, but the answer was never stored or shown. 14 minutes later Fyr marked the agent "said nothing for 14 min in a running turn", and the owner's Restart ended the gate run the agent was waiting on, about 30 minutes of work.

**Cause, from the protocol log and the event log.**
(1) The turn ran a long command (agy keeps it as a background task). Fyr updated itself in the middle of the turn, and the new fyrd adopted the agy process. The adopted adapter starts with no turn and no tools: it never saw the command start, so for it no tool was open.
(2) The owner's message steered the adopted turn (V0.agy-prompt-steer): the adapter made it a running turn whose end is the steer's answer. The open prompt answered end_turn at once, as agy does.
(3) The agent checked the command, streamed its answer and ended the step (`usage_update`). In a running turn the adapter showed a step's text at its end only when a tool or subagent it knew of was open, or a steer waited to be read. Neither held, so the text stayed in the buffer for the steer's stopReason.
(4) agy holds a prompt open while a command it started runs, so the stopReason never came. The text was lost with the process at the Restart.
(5) On the host side the adopted session counted the command as one open call only until the agent's next message (V0.adopted-open-tool (2)). After that it counted no open tool, so 14 minutes of quiet after the answer made the silence watchdog mark the process unresponsive, which also arms Fyr's own restart.

**The change.**
(1) **Shown at the step's end** (`internal/cli/agycli`). In a running turn, every `usage_update` shows the text the step wrote, whatever is open. The turn's end still shows what is left, and the result's text is still the whole turn's.
(2) **An answered turn is not silent** (`internal/agent`). The session keeps `answered`: the main agent's last output in the turn is its reply text, after its last tool call. A tool call or result, a message of the owner's that the agent takes (accepted or read), and a turn's start or end clear it. While it holds, the silence watchdog does not mark the process unresponsive, so Fyr does not restart it by itself, and `thread-run-silent-stuck` does not fire (`AgentState.Answered`). A deaf process is still caught: a message the owner sends after the answer clears the flag, and the ack watchdog (V0.143) still covers a message the process does not take.

**Not changed.** The owner's Restart stays. Fyr does no restart or interrupt by itself here, and nothing takes the focus: the answer lands in the conversation as any reply does.

**Tests.** Fake agy turn `steer-quiet`: a command Fyr never saw start, a steer, an answer, then silence with the steer's prompt open. `TestACPSteerReplyShownWithoutItsStopReason` failed before (no assistant message) and passes with the change. Fake CLI word `replied-silent`: an answer, then a turn held open. `TestAnsweredTurnIsNotMarkedSilent` failed before ("it said nothing for 0s") and passes. `TestThreadInvariantGhostDecisionLiveOutboxGhostBGAndSilentRun` adds the answered case.
