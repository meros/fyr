# V0.darwin-gate: the Mac build compiles again, and the gate compiles it on every PR

→ V0.hostload, V0.ci-gates. *Amends V0.ci-gates (1): `make test-ci` also type-checks the Go code for macOS.* No rule change.

Why: V0.hostload exported `HostMemory` and `HostLoadavg` for the new package, but only in the file built on Linux; `host_darwin.go` kept the old lower-case names. Every gate runs on Linux and compiled for Linux only, so the PR was green, and the first darwin compile was the release step on main. It failed on every push after that: no release was published and `deployable` stood still, for Linux hosts too.

(1) **The names.** `internal/cgroup/host_darwin.go` exports `HostMemory` and `HostLoadavg`. `internal/hostload/host_darwin_test.go` calls `cgroup.CanBurst` and `cgroup.Burst`, which the move had left without their package: a second break that only compiling the tests shows.

(2) **The gate.** `make go-vet-darwin` runs `go vet ./...` with `GOOS=darwin` for arm64 and amd64, which type-checks every package and its tests. `make test`, `make test-ci` and `make test-go` run it beside the other checks, so `pr.yml`, `test.yml`, `scripts/ci-local.sh` and the merge train all do. It uses the release's `CGO_ENABLED=0` and `-trimpath`, so the two share a build cache. It runs no darwin test: that needs a Mac.

(3) **The cost**, on 8 cores: about 4 s with nothing changed, 14 s after a change to `internal/cgroup`, and 1 to 2 minutes once on an empty build cache. It runs in parallel with the web checks and `go test`, which take longer.
