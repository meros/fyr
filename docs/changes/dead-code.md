# V0.dead-code: dead code and test-only helpers out of production files

No rule change.

Go functions with no caller are gone, and functions that only tests call
live in the tests' own `_test.go` files. What `go run
golang.org/x/tools/cmd/deadcode@latest ./cmd/...` still lists is used:
`internal/desktop` (built only into `cmd/fyr-desktop` with cgo), test API
that other packages' tests call (`core.Reduce`, `core.SettleWhenReached`,
`ghclient.ResetETags`, `peerlink.Serve`, `store.OpenMemory`,
`store.SchemaVersion`, the `access` route lists), and code other work owns.

- `quota.Service` no longer carries its own copy of the `agy` usage reader:
  fyrd wires `agycli.ReadUsage`, which scrubs launcher and API-key
  variables, and its test covers the read's time limit. A service with no
  reader reports no Antigravity usage.
- `usage.AccountID` is gone; fyrd calls `quota.AccountID`.
- The session and login functions of `claudecli` and `picli` that an
  `Adapter` method wraps are unexported; callers use the adapter.
- Web: unused exports in `desk-history.ts`, `decline.ts`, `agent-ui.tsx`,
  `heavy-queue.ts`, `usage.ts`, `provider-pick.ts` and `home.ts` are gone.
- Makefile: `web-layout-timing` (run by nothing) is gone; `make test-web`
  and `make test-timing` run the phase targets.
- `scripts/threadscore/` is gone: nothing runs it.
