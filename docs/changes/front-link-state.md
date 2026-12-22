# V0.front-link-state: linked-project sync and project groups have types of their own in the front

→ code structure of `internal/front` only; amends no rule. No rule change.

**Why.** The front kept the linked-project values it had already sent (a bounded ring) and its copy of the project groups as loose fields on `Front`, under the lock of the link caches. Clearing a failed send took that lock from a background goroutine only to delete one key.

1. **`syncRing` (`internal/front/linksync.go`)** remembers the values already sent to each member of a link (decision 0034). It has its own lock, a leaf; `claim` checks and records a key in one step, `release` forgets it after a failed send so the next frame tries again.
2. **`groupStore` (`internal/front/projectgroups.go`)** is the front's copy of the replicated project groups (decision 0047) and its KV record. `Front.mu` still guards it, because every read and write merges it with the hosts' copies in the link caches in one step.
3. The lock order in the package doc gains `syncRing.mu` beside `notifier.mu` and `runMu`. Commands, routes, KV records and what is sent to hosts are as before.
