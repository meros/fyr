# V0.front-cache-gap: the front saves a changed host's cache at most every 2 minutes, not every 30 seconds

→ 3.17, V0.cache-write-on-change (2), V0.front-cache-split. *Amends how often the cache is written.*

**Why.** V0.front-cache-split cut a save on a host with about 2,400 threads from 18 MB to 2 MB, more than the 0.3 MB a trial on a saved cache had shown. Just after a start many threads get a new `rev`, and those with an open pull request a new check time, so some 70 threads soon differ from the base. They stay in the host's file until the base is written again.

(1) **The gap** between two saves of a host is 2 min. A save on a normal stop or an update is made at once, as before.

(2) **What it costs.** After a crash or a power cut, a host that cannot be reached shows a state up to 2 min older than before the cut, where it was 30 s. A host that answers sends its whole state again, so nothing of it is lost: the cache holds no record of its own.
