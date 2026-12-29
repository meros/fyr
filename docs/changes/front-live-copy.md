# V0.front-live-copy: a phone that comes back reads another host's threads from the front it is connected to

→ 3.17, V0.api-http-only, V0.state-index, V0.front-delta-sync. *Amends who answers a client's read of a host's state. What a screen shows is the same; it is there sooner. Desktop and phone alike.*

**Situation.** The owner picks the phone up again. It is connected through one host and shows threads that run on another, over a slow link between the two.

**Why.** The front keeps a copy of each host's state in step with that host's stream. It used that copy only while the host was offline; a read of an online host went on over the link, for the list and for each 40 threads. The phone waited for a road that the threads had already come down.

*Amended by V0.live-copy-device: only for a device the host has accepted.*

*Amended by V0.live-copy-own-write: not while a write that went through the front is still on its way in the host's stream.*

(1) **The front answers from its copy** the state, `?index=1` and `?ids=` of a host it follows over a peer link and that is online. A client subscribes before it reads, and the front changes the copy and sends the frame under one lock, so nothing is lost between them. The host in the front's own process still answers itself.

(2) **Not for what it has not read.** While the front still reads threads that differ (V0.front-delta-sync), the list comes from the host, and so does a batch with a thread the front lacks or knows to be old.

(3) **A host's providers** can change with no sign on the stream (a login made outside Fyr). After it answered, the front asks the host for them, at most once in 10 s, and sends the clients a `profiles` frame when they differ. The same frame replaces the new read that V0.front-relink (2) made for providers.

(4) **A batch is threads only.** The client asks with `only=threads` and keeps the rest of the state as the index gave it. Before, the actions, goals and projects of the host came again with each 40 threads.

(5) `X-Fyr-Read-At` still marks only the state of a host that is offline.
