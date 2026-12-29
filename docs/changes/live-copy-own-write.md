# V0.live-copy-own-write: a read through a front finds what was just written through it

→ 3.17, V0.front-live-copy. *Amends V0.front-live-copy (1) and (2).*

**Situation.** The owner makes a thread or a project on another computer while the device connects again, over a slow link between the two computers.

**Why.** A write goes to its host, and the front's copy changes when the host's stream brings the write back. The answer to the write can come first. A client that read the state just then got one from before its own write: the new thread was missing, and the screen could say that it is not here anymore, until the frame came. Before V0.front-live-copy the host answered that read and had the write. `TestNeutralityThroughEitherFront` reads a project right after it made it, and failed now and then for this reason.

(1) **The host marks its stream after a write.** The answer to a write over a peer link carries `X-Fyr-Mark: <n>`, and the stream carries a `mark` frame with the same number after everything the write sent. A thread the stream holds back (one is sent at most every 100 ms) goes out before the mark. A mark is higher than each one before it, also after a restart.

(2) **The front answers from its copy only when it has heard the mark** of the last write that went through it, whoever made it. Until then the host answers the read, as it does for what the front has not read. That is about as long as the write's frames are on their way.

(3) **A new stream begins with a mark.** The front reads the host's state after it subscribed, so that state holds every write answered before.

(4) A host from before this change sends no mark, and the front answers as before. An older front passes the frame on, and a client ignores a frame it does not know.
