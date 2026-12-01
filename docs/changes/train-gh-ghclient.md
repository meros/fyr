# V0.train-gh-ghclient: the merge train's gh runner is ghclient.Runner

→ V0.github-split, V0.merge-train. No behaviour changes.

V0.merge-train added a `TrainGh github.Runner` field to the engine, and V0.github-split moved `Runner` to `internal/ghclient`. Each PR built alone. Both merged, and main stopped building (`undefined: github.Runner` in `internal/engine/engine.go`). The field now names `ghclient.Runner`, the same function type.
