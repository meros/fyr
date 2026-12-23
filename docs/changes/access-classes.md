# V0.access-classes: every command and route is read, view or write in one table, and the drive switch goes by it

→ decision 0042 rule 2 and Amendment 1 (5), slice 1 (first part). *Amends V0.158 and 0030 3.7: an install switched off on a host was refused every call that was not a GET.*

*Amended by V0.route-class-at-registration: a route's class is written where it is registered, and `internal/access/routes.golden` lists them; the route tables are gone.*

**Why.** A read-only client (0042) must be refused what changes things and served what only reads or changes its own view. The HTTP method cannot say which: read marks and presence are POSTs, a search is a POST that runs a model, and one `POST /api/command` carries both `thread.markSeen` and `pr.merge`. The drive switch of a host already decided by the method, so an install switched off there could not even clear unread.

1. **One table**, `internal/access`, imported by the front and the host. It gives each command an owner can send (the 117 `core.Kinds` that take the owner and the front's 11 `front.*` commands), each route of the host and each route of the front one class:
   - `read`: changes nothing;
   - `view`: changes only the owner's view or this client's own record: read marks, a snooze, a pin, presence, a visit of the board, the order and marks of hosts and projects, this device's push subscription and what it is told;
   - `write`: anything an agent, a repo, a provider, a project or another device can notice. `thread.settleWhenDone` and `thread.settleWhenMerged` arm a Rule that settles later: write. A forwarded port (`POST /api/front/forward`, `GET /forward/open`, the host's `POST …/forward/{port}`) is write (Amendment 1 (4)). All of Settings → Sign-in and Hosts but their state reads is write (rule 5).
   - Two routes take their class from what they carry: `POST /api/command` and `POST /api/front/command` from the command's kind, and the front's `/api/h/{id}/…` from the host's route it forwards.
2. **What the table does not name is write.** A route is matched to the table as the server's own mux matches it, so an unknown path or a method the route does not take is write too.
3. **Kept whole by tests.** `TestEveryOwnerKindHasAClass` walks `core.Kinds`, `TestEveryHostRouteHasAClass` the host's routes (now listed by `Server.RoutePatterns`), `TestEveryFrontRouteHasAClass` the front's (with push, sign-in, hosts, the well-known answer and the web client on), and `TestEveryFrontCommandHasAClass` the commands the front's command route takes. Each fails on a command or route that has no class, and on an entry that names one that is gone.
4. **The drive switch uses the classes** (Amendment 1 (5)). A host that takes no commands from an install serves it `read` and `view` and refuses a `write` with 403 and the same message as before, before anything changes. A command is refused by its kind in the command route. Checked through two real installs over the pinned link: switched off, the install marks a thread read and visits the board, and its search is refused.

What is not here yet: the read-only switch on a client and the front's and the host's refusal of a locked client's writes (the second part of slice 1), which use this table.

*Tests:* `internal/access` `TestWhatIsNotInTheTableIsWrite`; `internal/core/hostkinds` `TestEveryOwnerKindHasAClass`; `internal/server` `TestEveryHostRouteHasAClass`, `TestTheDriveSwitchGoesByClass`, `TestLinkHandler`; `internal/front` `TestEveryFrontRouteHasAClass`, `TestEveryFrontCommandHasAClass`, `TestTheClassOfACall`; `internal/testkit/authtest` `TestTheDriveSwitch`.
