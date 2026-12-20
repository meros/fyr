# V0.owner-host-busy: GET /host/busy on the owner socket says whether this host runs anything

→ docs/API-v0.md (Owner socket), V0.130, V0.old-routes-end.

A local script that restarts fyrd (for a new build at night, say) must know that no turn runs. It read `GET /api/state` on the loopback port, which V0.old-routes-end removed, and every TCP route needs a session anyway. The owner socket, which no auth mode gates and which only this user can open, now answers `GET /host/busy` with `{"runs": n, "tasks": n, "deploy": bool}` for this install's own host, not the hosts it follows:

- **runs**: threads whose agent is in a turn or starting one (`agent.Manager.Inspect`: `TurnLive` or `Starting`). A live agent between turns is not a run.
- **tasks**: threads with a background task (`BG > 0`) or a heavy job's slot (`cgroup.Jobs.LiveThreads`), each thread once.
- **deploy**: `deploy.Deployer.Busy()`: a deploy builds, tests, drains or waits out its probation.

A front with no host in its process has no such route (404), so a script that restarts only on a clean answer leaves it alone. `fyr host busy` prints the three and exits 1 when any is set. Read-only; no auth mode changes.
