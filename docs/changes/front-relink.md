# V0.front-relink: after a short break between two hosts, the clients get what changed meanwhile

→ 3.17, V0.stream-liveness, V0.state-index. *Amends what a front does when its stream from a host is made again. Desktop and phone alike: it is in the front.*

**Situation.** The owner looks at a list on the phone, through one host, with threads that run on another. The link between the two hosts breaks for a second.

**Why.** A front tries a broken stream again at once and twice more before it shows the host as offline, so that a blip draws nothing. It then reads the host's state, and kept it to itself: the clients read a host's state again only when its reachability changes, and here it never did. A thread, project or workspace that changed in the gap stayed old on every open client until it changed once more or the client reconnected. The list looked live and was wrong. (The timelines were right: a client reads them again when the host's `since` moves.)

(1) **The front sends what differs** between what it held and the new snapshot, as the frames the host would have sent: the threads whose `rev` or attention moved, the projects (also a deleted one), goals, stacks, live slots, trains, provider policies, a deploy and a stall. The marks, the project groups and the hosts already had their frames.

*Amended by V0.front-live-copy: providers have a frame now.*

(2) **What a frame cannot say ends the clients' streams:** a thread that is gone, other providers, actions or capabilities, or more than 200 changed threads (a client's queue holds 512 frames). Each client opens its stream again and reads the threads that differ, as after a drop of its own. A drop that short does not show.

(3) **A host that did show as offline** sends none of this: its return makes the clients read its state, as before.

Nothing takes the focus or changes what the owner types: the records arrive as any live change does.
