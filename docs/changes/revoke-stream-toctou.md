# V0.revoke-stream-toctou: close the revoke-vs-stream-subscribe TOCTOU window and bypass /auth in the service worker

→ amends V0.157, V0.sw-navigate-fetch (`internal/front/front.go`, `web/src/sw.ts`).

While investigating the `web/test/auth.e2e.mjs` revoke flake (whose primary cause was fixed in `V0.sw-navigate-fetch`), two remaining gaps on the revocation and sign-in path were found:

1. **Stream subscribe TOCTOU (`internal/front/front.go`)**. `withAuth` validated a device session before `serveStream` registered its cancel function with `f.streams.add(p.ID, cancel)`. A `Revoke` running between those two steps ran `f.streams.close(p.ID)` before the stream was registered, leaving the revoked device's SSE stream open. `serveStream` now re-checks `f.opt.Auth.Has(p.ID)` after `f.streams.add` and returns `f.signedOut` (401) if the device was already revoked.
2. **Service-worker `/auth` bypass (`web/src/sw.ts`)**. `isPrivate` did not exclude `/auth` or `/auth/`, so an already-installed service worker intercepted navigations to `/auth/once#...` and could fall back to the cached `/index.html` on offline or slow mobile networks instead of letting the sign-in flow reach the host. `isPrivate` now bypasses `/auth` and `/auth/`.
