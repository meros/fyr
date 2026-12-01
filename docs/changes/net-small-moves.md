# V0.net-small-moves: helpers that were wired in the wrong place move next to what they are about, with direct tests

→ amends V0.dedup-kv-backoff (where the backoff lives). No behaviour changes: every move keeps the code as it was and only renames the call sites.

Why: a few helpers sat where they were first needed, not where they belong. The reconnect backoff lived in the HTTP guard although nothing in it is about HTTP; the pure parts of a project link were mixed with the commands that take the front's lock; and `cmd/fyrd` held dial and ledger helpers that no test reached.

1. `httpguard.Backoff` is `retry.Backoff` (`internal/retry`), used by the front's stream and the peer mesh as before.
2. The pure parts of a project link (`sharedKeys`, `linkMember`, `sharedOf`, the `*AtOf` stamps, `newestMember`, `newLinkID`, `checkShared`) are in `internal/front/projectlink_values.go` with direct tests; the commands and the locked syncs stay in `projectlink.go`.
3. The resolve file read at each dial is `peerlink.ResolveFile`, and the WebPKI client that probes a node's Serve endpoint is `peer.ServeClient`, both tested; `cmd/fyrd` only calls them.
4. The ledger's hashed account id is `usage.AccountID` and how a provider is billed is `usage.BillingOf`, both tested; `cmd/fyrd`'s `accountOf` still finds the quota identity and the profile.
