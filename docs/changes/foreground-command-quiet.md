# V0.foreground-command-quiet: a foreground command that exits non-zero is not a failed agent

→ V0.16, V0.195, V0.idle-exit-ends-tasks. *Amends V0.16: the timeline's task lines.*

Why: the agent CLI reports every foreground Bash as a `local_bash` task, also one a subagent runs, and ends it `failed` when its exit code is not 0. Fyr logged every task end and showed each failed one as a red "Agent failed: <description>" line. A subagent that checked a folder was gone with `ls` (exit 2, the answer it wanted) put "Agent failed: Remove nested node_modules copy" under a thread that had finished well. A command's exit code is a tool result: the agent reads it and the tool call already shows it.

(1) **A foreground command gets no timeline line.** A `local_bash` task that is not backgrounded and not a Monitor is still tracked as a task (the gate, quiet waits and the CPU count read it), but its start and end are not written to the timeline, nor its end when the agent process is lost. A foreground Bash the agent moved to the background (V0.background-on-message) is background when it ends, so its end keeps its line.

(2) **A command is called a command.** A task line carries the task's type; the client says "Command failed: Build" for a background command and keeps "Agent …" for agents. Lines written before this change keep their text.

(3) **Caught by the daily scan.** `fyr-improve`'s `signals.py` lists the red task lines of the window by task type, and the skill names the kind **false-failure**: a red line or a failed state for something that did not fail.

Tests: `internal/core/tasklog_test.go`, `web/test/tasks.test.ts`.
