# V0.agy-steer-read-idle: a steer sent while agy waits on a command is read at the agent's next output

→ amends V0.agy-prompt-steer (4). Closes #996.

**Why.** On agy a message sent during a turn was marked read one step late when the agent was waiting on a command it had started. agy reads such a steer at once and answers it in its very next reply, but the adapter waited for the step after that reply. The web places a message in the conversation when it is read, so the owner's question landed below the answer to it, and the reply that followed (about the command) looked like the agent had ignored it. Seen on one thread: question 08:17:44, answer 08:18:19, "read" 08:23:07, when the agent's next tool call came. The agent was waiting on a long build that the memory guard had frozen, which stretched the gap to 5 minutes.

**What agy does.** A step ends with `usage_update`; the tool calls that follow run between steps. A steer that comes while the model writes is read after that step (V0.agy-prompt-steer (4), measured on 1.5.26). A steer that comes between steps is read by the next model call: its first output answers it, with no `usage_update` before it (logs of 11 Dec, agy 1.5).

**The change (`internal/cli/agycli`).** The session keeps `betweenSteps`: set by `usage_update`, cleared by a text or thinking chunk, false when a turn starts. A steer taken between steps counts its step as already ended, so the agent's next output marks it read before that output is shown. A steer taken while the model writes is read as before.

**Not a bug in the adapter: the cancel in the second case.** On the other thread the issue names, the `session/cancel` 2.6 s after a steer came from a client's `thread.interrupt` command (events table, `actor: device:legacy`), not from Fyr. Nothing in the adapter or the engine cancels a turn on a send. The cancel ended the steer's prompt, and the owner typed "continue". Telling a deliberate Stop from a slip of the finger is a client question, followed up on its own thread.

**Tests.** The fake agy's `steer-while-tool` turn ends a step, starts a command and waits; the steer is answered at once. `TestACPSteerWhileWaitingOnAToolIsReadAtOnce`: the message is read before the answer, `accepted → started → completed`, one successful end. Red before the change; with it, the steer, queue and interrupt tests pass with `-count=40` beside four busy loops.
