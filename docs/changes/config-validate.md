# V0.config-validate: fyrd checks its config once before wiring, and the update policy lives in internal/deploy with tests

→ V0.51, V0.111, V0.126, V0.host-updates, V0.update-now-fresh, V0.versioned-releases, V0.release-without-gh, #153, #159. *Moves code; the update policy does not change. Config problems are reported in one place and the same way.*

Why: the update policy (which fyr.deploy ask runs by itself, what Update now does, how the watcher starts an install) was closures in `cmd/fyrd/wire_deploy.go` with no test, and the watcher and Update now each built their own fyr.deploy request. Config problems were found in three places: bad JSON and a bad role ended fyrd from inside `loadConfig` and `override`, a bad update channel or `updateKey` was only logged deep in the deploy wiring, and a front without hosts ended fyrd when the front started.

(1) **The update policy is the Deployer's.** `Deployer.Gate(ctx, dir)` is the gate of V0.111: a local build of a checkout waits for the owner's press, an ask without one gets the channel's newest release (and waits when the release cannot be read, or the host reads none). `Deployer.UpdateNow(kick)` is V0.126: refused with `ErrUpdateRunning` while an update runs; else it ends a local build's pause, clears the bad mark, starts the newest release and kicks the watcher. Both it and a watcher without its own `Start` install through one private `startDeploy(trigger, sha)`, which builds the request and logs only a failure that is not `ErrReportLater`. fyrd only wires them to the engine. Tests: `internal/deploy/policy_test.go`.

(2) **`loadConfig` returns `(config, error)`**: bad JSON, or a file that exists and cannot be read, is an error; a missing file is the defaults. `override` returns the `-hosts` flag's syntax error instead of exiting and checks nothing else.

(3) **`config.validate() []error`** runs once in `main`, after the flags and before any wiring, and every problem is logged there as `config: <field>: …`. Each is a `configProblem` with its field and whether it is fatal.

(4) **Fatal or a warning, the same rule for every field.** A problem is **fatal** when the install cannot do what its role says; it is a **warning** when fyrd has a safe fallback, and the message names it.
- `role` not host, front or both: fatal (no role to run).
- `updateChannel` not main, stable or a version: warning, the host follows main.
- `updateKey` not an ed25519 public key: warning, no release verifies, so the host installs none (it never installs an unverified one).
- a `hosts` entry whose URL has no host: warning, the front leaves it out (the same test the front makes before it follows a host).
- a front with no host left to follow: fatal.

(5) **Not in this change.** The leftover sweep (`cmd/fyrd/leftovers.go`) stays where it is; another change moves it.
