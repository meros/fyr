# V0.front-notifier: the front's pushes are sent by a notifier with its own lock

→ code structure of `internal/front` only; amends no rule. No rule change.

**Why.** One lock on the front (`Front.mu`) guarded the link caches and, next to them, the delayed pushes, while presence and the held pushes hung off the same object. The push code ran its timers and KV writes under the lock that every host frame takes, and nothing but comments said which state belonged to whom.

1. **`notifier` (`internal/front/notify.go`)** owns presence, the held pushes (quiet hours, the away batch) and the delayed pushes with their timers and KV record (`front.pendingPushes`), and the record of which client made which push subscription (`pushsubs.go`). Its lock guards only the delayed pushes; the subscriptions keep the small lock of their own they had.
2. **It reads the hosts through `notifyHosts`** (host count, a thread by host and id, a goal's hold, a standing-still goal, a pending push's thread now), which Front implements in `notifyhosts.go`; each of those takes `Front.mu` itself. The stream code still plans pushes with `Front.mu` held, through thin adapters that pass the host's name and install id.
3. **Lock order**, in the package doc: `Front.mu`, then `notifier.mu` (or `runMu`); nothing is locked under `notifier.mu`, and the notifier never calls into Front with it held. A delayed push that fires now drops its entry under the notifier's lock and reads the thread afterwards under `Front.mu`.
4. Pushes, their timing, the KV record and every route are as before.
