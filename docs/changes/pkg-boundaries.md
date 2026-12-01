# V0.pkg-boundaries: tighter package boundaries, no change in behaviour

Mechanical moves from the architecture review:

1. `SourceSum` (V0.81) and its `skipDirs` move from `internal/deploy` to `internal/release` (`sourcesum.go`), beside the manifest's `ServerSum`. `cmd/fyrrelease` no longer imports `internal/deploy`, so the release tool stops pulling in core, runner, kvstore, httpguard and launchenv; `go list -deps ./cmd/fyrrelease | grep fyr/internal` lists `internal/release` only. deploy calls `release.SourceSum`.
2. The words of a push (`AttentionDetail`, `effectText`, `approvalDetail`, `friendlyApprovalTool`; V0.notification-polish) move from `internal/front/notify.go` to `internal/notify/text.go`, with `TestPushSaysWhatTheRowSays` in `internal/notify/text_test.go`. The front keeps the scheduling. The file says it mirrors `web/src/approvals.ts` and `web/src/rows.ts`. The front tests left behind are now `internal/front/notify_push_test.go`.
3. One client for the owner socket: `session.OwnerClient(sock, timeout)`, used by `fyr auth`/`fyr device` (`cmd/fyr/authcmd.go`) and the desktop app (`internal/desktop/owner.go`). It takes the socket path, not the data folder, because the desktop app holds the path.
4. `internal/github/deploy.go` is now `deployments.go`: it is GitHub Deployments, not `internal/deploy`.
5. The package docs of `internal/session` and `internal/principal` (auth and authn before #799) point at each other: session is browser sessions, devices and the owner socket; principal is who acts on a request.

Tests: the existing ones, moved where their code went; `internal/core/vocab_test.go` follows the two renamed files.
