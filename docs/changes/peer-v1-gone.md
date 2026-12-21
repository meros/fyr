# V0.peer-v1-gone: an install that speaks only fyr-peer/1 is no longer followed; the one-way route is gone

→ amends V0.174 (1) and (4) (an older peer "keeps the per-request route"; the front sends "over the mesh, else the old `/1` per-request route"), V0.158 (2) (the peer port's ALPN) and decision 0030 Amendment 1 (7), (13) and its acceptance line "an older peer works one way". SPEC 3.17 already states the link as `fyr-peer/2` and needs no change; V0.174 sits in the closed table of SPEC 0.5, so this entry is its amendment.

Why: every install has spoken the two-way link (`fyr-peer/2`) for a long time, and the one-way route kept a second transport in the front, a second sync path and a status that called a host "up" when it had no link. An install still on a build from before the two-way link is no longer followed; the owner accepted that.

(1) **No one-way route.** The front reaches a paired host over its two-way link and over nothing else (`front.PeerEndpoint` has no `Dial`). Roster sync runs only over an up link; the mesh opens the link and starts a sync round when it is up, as before.

(2) **An old build is named.** A host that answers a link dial with `fyr-peer/1` only gets no link. Its link is `down` with `older-version`, and the text and Settings → Hosts (one component on the desktop and the phone) say it runs an old build and should be updated. fyrd logs one line per streak: `peer: <name> runs an old build (fyr-peer/1 only): update it; it is not followed until then`. It is dialled again each minute, as before.

(3) **Pairing keeps its dial.** Pairing (`/pair/tailnet`, `/pair/invite`) still proves the other install's key with one `fyr-peer/1` handshake and sends one request on that connection (`peerlink.Dialer.DialTLS`, `peerlink.Once`). The peer port still answers `fyr-peer/1` for it. `peerlink.Serve`, `Dialer.Client`, `Dialer.Transport` and `peer.Env.Client` are gone; `peerlink.ServeMesh` with no link handler closes `fyr-peer/2` connections.

Tests: `internal/front` (`TestLinkTransportPrefersThePeerLinkAndFallsBack`, `TestDropPeers`, `TestAPairedHostIsFollowedOverThePeerLinkWithTheOldListenerGone`) now run over real two-way links; `internal/peerlink` `TestAnOlderPeerHasNoLink`; the pairing-port tests (`internal/peerlink`, `internal/peer`, `internal/testkit/authtest`) use the pairing dial.

What the owner sees while typing: nothing appears by itself; a host on an old build reads "it runs an old build of Fyr: update it" in Settings → Hosts instead of being shown up.
