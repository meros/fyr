# V0.revs-across-restart: a thread that a restart of its host did not change keeps its rev

→ 3.17, V0.state-index, V0.front-delta-sync. *Amends when a thread's `rev` moves. Nothing the owner sees changes, but how soon it is there.*

**Situation.** A host was updated. The owner opens the phone.

**Why.** Clients and fronts read a thread again when its `rev` moves, and a host gave every thread a new `rev` when it started. So after each update every phone, desktop and front read every thread of the host: thousands of threads on a host in long use, over a phone network or a slow link between hosts, for nothing.

(1) **A stop stores each thread's `rev` and a hash of its DTO** (without the `rev` and the token total, which the meter adds after the load from its own ledger). It is one write of the key-value store, at a stop only.

(2) **A start puts the `rev` back** on each thread whose DTO hashes the same after the start's repairs, before a client can connect. What the restart did to a thread (a run it ended), another project name, and a build that shows a thread in another way change the hash: those threads get a new `rev`, as all did before.

(3) **The stored revs are used once.** After a crash there are none, and every thread gets a new one. An older build ignores them.

(4) **Clients need no change:** an unchanged `rev` in the index is a thread they do not read.
