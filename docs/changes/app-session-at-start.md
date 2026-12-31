# V0.app-session-at-start: the desktop apps sign in when they start, a new install requires sign-in from its first run, and Settings → Hosts says what still uses the old link

*Amended by V0.mac-loopback: on macOS the app makes these requests without the system's resolver.*

→ decision 0030 Amendment 2 (2), V0.157, V0.160, V0.desktop-chromium, V0.mac-shell-align. The first of the two steps that end observe mode (0030 Amendment 2 (1)); the second removes the modes.

Why: the Linux app and Fyr.app asked for a one-time link only when the window's page answered 401. An install that observes refuses nothing, so the app ran there with no session, and its own requests counted as ones that enforce would refuse. Those requests kept resetting the three clean days of rule 3, so such an install never enforced by itself, and any local process stayed the owner meanwhile. A new install began in observe mode for no reason: nothing on it used the old ways in yet.

(1) **The apps sign in first.** Before the window's first page, the app reads its own `fyr_session` cookie and asks the front's `GET /auth/status` whether it still works. When it does not (no cookie, or a revoked or expired one), the app gets a one-time link from `owner.sock` and redeems it itself (`POST /auth/once`, as the app's user agent, so Settings names the device "The Fyr app on Linux" or "on macOS"). It then puts the session cookie in the window's store, with the same attributes as the front's own cookie. The page the owner asked for, for example a thread from a notification, then loads signed in. No sign-in page shows, and no 401 is waited for. The question takes at most 4 s. When it cannot tell, or fyrd is somewhere else, the window loads as before, and the 401 and failed-load paths stay as they were. Linux: `internal/desktop/session.go`, asked from `setupMain`. macOS: `Session.swift`, asked from `Window.make`. A first start that opens on the one-time link asks nothing more.

(2) **A new install enforces.** When fyrd's open of `fyr.db` creates the database (`store.Fresh`), both ways in are stored as `enforce` from the start (`session.NewInstall`, by "new install"). An install that already has a stored mode keeps it, and so does an install updated from any earlier release: the release still changes no mode. On a new install a browser without a session gets the sign-in page, `fyr open` signs this machine's browser in, and the old host listeners are not opened.

(3) **What still uses the old link.** `GET /api/front/peer/state` gains `oldLink {hosts, fronts}`, which is absent when nothing uses the old link:
- `hosts` are the hosts this front reaches over tailscaled's whois link or a configured address: any host without a pinned link, and a paired host whose link is down while it still answers. `paired` says which of the two it is.
- `fronts` are the installs that reached this host's old listener (the whois listener or a loopback host port) in the last 24 hours, by the install id the request names, else by the tailnet name of its address. An install whose pinned link is up again is left out. The record is kept in memory and holds at most 32 entries.

Settings → Hosts shows each entry on one line with what to do (pair the hosts under Add a host), on the desktop and the phone alike (`OldLinkNote`, `peers.ts` `oldLinkNote`). It is how the owner checks that every install is on the pinned link before the release that removes the old link.

What the owner sees while typing: the note is in Settings → Hosts only. It appears and goes with the page's 5 s poll, beside the list, and takes no focus.
