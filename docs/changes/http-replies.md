# V0.http-replies: the host's HTTP handlers share one reply and error path

No rule change. The wire bytes of every route stay as they were.

(1) **Replies.** `api.Fail(w, status, msg)` answers `{"error":msg,"ok":false}` and `api.Error(w, status, msg)` answers `{"error":msg}`, with the field order the routes used to write as maps. `api.Shape` names which of the two a route uses. Routes that add a field to a failure (`signedOut`, `trust`, `locked`, `needBrief`) still write their own map.

(2) **Errors with a status.** `api.StatusError` carries the HTTP status of an error (`api.WithStatus`, `api.Errorf`). `api.StatusOf` reads it through wrapping and gives 500 for any other error.

(3) **The usual route.** `api.Handle[Req, Resp](limit, shape, fn)` decodes the body with its cap and `api.DecodeBody`'s answers (400 bad JSON, 413 too large), calls `fn`, and answers its `Resp` with 200 or its error in the route's shape. `POST /api/search`, `POST /api/fs/mkdir` and the owner socket's `POST /auth/owner`, `/pair/join` and `/host/remove` use it.

(4) **The thread lookup.** `Server.threadOf` is the thread named by the path's `{id}`, or the 404 `{"error":"no such thread"}`. Every host route that answered that 404 by hand uses it.

(5) **One decode.** `httpguard.ReadStatus` decides 413 or 400 for a body that does not decode. `api.DecodeBody` (JSON answer) and `httpguard.DecodeJSON` (plain text answer, the peer protocol) both use it, so the two helpers differ only in the reply format their routes already have.

(6) **Pinned.** `internal/server/testdata/replies.golden` and `internal/peerwire/testdata/owner_replies.golden` hold the status, content type and body of each route's success and error paths. They were recorded from the code before this change. `go test -run Golden -update` rewrites them when a change means to change a reply.

Not converted here, because other work owns these files right now: `internal/front` (`authapi.go`, `ownerroutes.go`, `passkey.go`, `authmw.go`, and the rest of the front's `map[string]any{"ok": false, …}` replies), `cmd/fyrd`, and the `api.Reply{Error: …}` replies of `internal/engine` and `internal/provider`. The peer protocol (`internal/peer`) answers in plain text on purpose and keeps it.
