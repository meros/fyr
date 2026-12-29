# V0.front-delta-sync: a front reads of another host only the threads that differ, the open ones first

→ 3.17, V0.state-index, V0.front-raw-threads, V0.front-relink. *Amends how a front reads a host's state when it connects. The clients and the live stream are as they were.*

**Situation.** The owner looks at the phone, through one host, for threads that run on another, and the link between the two is slow or just came back.

**Why.** At each connection a front read the host's whole state in one answer, with a limit of 30 s, and only then showed the host as online. Of a host with some 2,400 threads about 99 % of that is settled threads that did not change. On a poor link the answer never fitted the limit: the front threw away what had come and began again, for ever, with the link full.

(1) **The list, then what differs.** The front asks for the index (`/api/state?index=1`) and compares it with what it holds, also from its cache on disk. It reads a thread whose `rev` or attention state differs or that it does not have, and drops one the host does not list.

(2) **Open threads first.** They are 1 to 2 % of the threads. With them the host is online; the settled and archived ones follow beside the live stream.

(3) **In parts that stay.** 50 threads an answer, four answers at a time, each kept as it arrives. A link that breaks goes on from there. The 30 s limit is for each answer.

(4) **`?ids=…&only=threads`** answers the threads without the rest of the state, which would come again with each batch. A host from before it sends the rest too, and the front ignores it.

(5) **Against the live stream.** The front subscribes first, as before. A thread that a frame changed while it was read keeps the newer copy. Otherwise the host's copy is taken, also with a lower `rev` (a host whose clock went back).

(6) **A host from before the index** answers its whole state, and the front takes that.

(7) **`TestSyncBench`** (`FYR_SYNCBENCH=1`, a few minutes at most) measures how long a change on another host takes to reach a phone: two installs, a peer link and a phone connection with delay and limited bandwidth, and 2,400 threads.
