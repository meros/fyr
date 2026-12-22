# V0.fyrd-composition-root: fyrd's startup is one composition root, where each wire step takes its inputs as arguments and returns what it makes

→ V0.182 (3), V0.183 (1). No rule change.

The problem: `host.serve` ran its wire steps on one shared `wiring` struct of about forty fields. Each step copied the fields it read into locals and wrote what it made back, and only a comment said which step had to run first: a step that read a field before its maker ran saw nil, and the compiler could not tell. The front started by two paths (role front, and role both inside the listeners step), and the peer side had three layers (fyrd's `peerSide`, then `peerwire.Deps`, then `peerwire.Start`) with nil-interface guards between them.

(1) **The steps are functions.** `host.serve` (`cmd/fyrd/main.go`) makes a `hostBase` (the config, the host, the listener and what fyrd started with, which no step changes) and then calls `wireQuota`, `wireUsage`, `wireAgents`, `wireProjects`, `wireHeavy`, `wireGuard`, `wireDeploy`, `wireBackground`, `hostServer` and `wireListeners` in that order. Each takes what it needs from the steps before as arguments and returns what it makes (`heavyParts`, `githubParts`, the deployer, the setup checker, the server, the front and the servers), so a part cannot be used before it is made. The one value that is read before it exists, the peer environment for the setup checker, is an `atomic.Pointer` declared in `serve` and handed to both steps.

(2) **One way a front starts.** `runFront` (`cmd/fyrd/servers.go`) makes and runs the front with its peer side, then serves it on the main listener and its sockets, in role front and in role both. Role both adds the host's `/mcp` beside the client, the client switch of a client-only deploy and the well-known listener for Tailscale Serve, as before.

(3) **The peer side is one layer.** fyrd's `peerSide` is now `peerwire.Side` (`internal/peerwire/side.go`): `NewSide` opens the roster and makes the environment, `Start` runs it, and a nil `Side` answers as an install with no peers. fyrd keeps only `peerConfig`, which reads the config into `peerwire.SideConfig`. A missing host or front is passed as an untyped nil, so no guard against a nil pointer in an interface is needed.

(4) **Order.** Start and shutdown do the same things in the same order. Three assignments moved earlier, before any listener they affect serves: the peer side is opened before the pipe in role both, and the server's owner login and the setup checker's peer environment are set before the front starts instead of after.

Tests: the existing tests of `cmd/fyrd` and `internal/peerwire`; the start log of role both, host and front compared line by line between this build and the one before.

*Amended by V0.github-client: `wireDeploy` returns one `*github.Client` in place of `githubParts`.*
