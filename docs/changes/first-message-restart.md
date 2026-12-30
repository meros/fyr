# V0.first-message-restart: a message that waited for its process is delivered after a Fyr restart

→ amends V0.6, V0.33 and V0.90 (SPEC 3.3, Restart).

**Why.** A message is in the conversation (and the outbox, `sent`) the moment Fyr records it, before the thread's process has started and before Fyr writes it. When Fyr restarted in that gap (a self-update lands every hour or so, and an agy start takes about 10 s), the message died with the delivery that held it. The runner kept the new process and the next Fyr adopted it, but nothing ever wrote the message: the thread sat idle with one unread message, no run, until the next message from the owner or another thread started a run without it. On one day four threads made together at the moment of an update, and one made 18 s before another, waited 5 to 12 minutes, and the owner had to send the first message again. Without a kept process, the restart marked the message `lost` instead. It hit agy threads because their slow start widens the gap; it is not agy's handshake.

1. **Pending.** A message Fyr has recorded but not yet handed to a process is `pending` in the outbox, with the sender's words and thread. Its delivery clears the mark, just before Fyr writes it.
2. **Restart.** `host.restarted` sends every pending message again (an effect that only delivers; the conversation already shows the message, once), to the kept process or a new one, and the row reads Starting until the run starts. A restart that kept no process still loses the messages a process had. A pending message is never `lost`, and a start that waited only for pending messages does not fail.
3. **The freeze still holds.** A resend made while the owner's freeze holds waits for the thaw, like any send.
4. A process restart in the same Fyr (V0.143) leaves a pending message to its own delivery, so it is not written twice.

*Amended by V0.start-survives-update: a start that Fyr's own stop cuts leaves its message pending too, instead of failing the run.*
